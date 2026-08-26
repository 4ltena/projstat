package tui

import (
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/4ltena/projstat/internal/annot"
	"github.com/4ltena/projstat/internal/model"
	"github.com/4ltena/projstat/internal/tui/state"
)

// multiAttentionSnapshot builds three OffTrack projects (same SubStage
// combination panel_test.go's attentionSnapshot uses, proven by
// state's own TestBuildAttachesHealthAndSession to land at OffTrack),
// ordered by decreasing recency so Attention()'s initial order is fully
// deterministic: proj/a, proj/b, proj/c. attentionSnapshot (panel_test.go)
// only has two projects, not enough to reproduce a cursor that starts
// somewhere other than index 0 — see
// TestPriorityBumpsFollowTheSameRowAcrossAReorder, which needs that.
func multiAttentionSnapshot() state.Snapshot {
	const now = int64(1787000000)
	day := func(n int64) int64 { return now - n*86400 }
	mk := func(path string, lastActivity int64) model.Project {
		return model.Project{
			Path: path, Name: path, Stage: model.StageCoding, SubStage: "⑤ 最終レビュー・マージ前",
			Signals: model.Signals{
				IsGitRepo: true, Branch: "main", OnFeatureBranch: true,
				HasUpstream: true, Ahead: 1, LastActivityUnix: lastActivity,
			},
		}
	}
	projects := []model.Project{
		mk("proj/a", day(31)),
		mk("proj/b", day(32)),
		mk("proj/c", day(33)),
	}
	return state.Build(projects, nil, nil, nil, now)
}

// newAnnotatedTestDashboard is newTestDashboard (app_test.go) plus a real,
// temp-directory-backed annotation store and undo stack — the two fields
// Run wires (see app.go's Run) that newDashboard alone leaves nil. Every
// Handler this task adds guards a nil d.annots, which is exactly what keeps
// every *other* test in this package (built via newDashboard or
// newTestDashboard, never touching annotations) safe without also wiring a
// store — see the dashboard struct's own doc comment on annots/undo.
func newAnnotatedTestDashboard(t *testing.T, w, h int) (*dashboard, *tview.Application, tcell.SimulationScreen) {
	t.Helper()
	d := newDashboard(attentionSnapshot())
	store, err := annot.Open(t.TempDir())
	if err != nil {
		t.Fatalf("annot.Open: %v", err)
	}
	d.annots = store
	d.undo = NewUndoStack(undoStackLimit)

	screen := tcell.NewSimulationScreen("UTF-8")
	app := tview.NewApplication()
	app.SetScreen(screen)
	screen.SetSize(w, h)
	d.wire(app)
	app.ForceDraw()
	return d, app, screen
}

// TestPriorityUpAndDownClampAndPersist covers ">" and "<": both reach the
// selected row (Attention has default focus) through chromeKeys() rather
// than a per-panel Handler, clamp at the brief's own bounds [0, 3], and
// persist to the real store, not just the live snapshot.
func TestPriorityUpAndDownClampAndPersist(t *testing.T) {
	d, app, _ := newAnnotatedTestDashboard(t, 80, 50)
	path := d.attention.Selected()
	if path == "" {
		t.Fatal("expected a selected row on the Attention panel")
	}

	for i := 0; i < 5; i++ {
		press(app, d, '>')
	}
	if got := d.annots.Get(path).Priority; got != 3 {
		t.Errorf("Priority after 5x '>' = %d, want clamped to 3", got)
	}
	if row, ok := rowByPath(d.snap.Rows, path); !ok || row.Annotation.Priority != 3 {
		t.Errorf("live snapshot row Priority = %+v, want 3 (setRowAnnotation should update it immediately)", row.Annotation)
	}

	for i := 0; i < 10; i++ {
		press(app, d, '<')
	}
	if got := d.annots.Get(path).Priority; got != 0 {
		t.Errorf("Priority after 10x '<' = %d, want clamped to 0", got)
	}
}

// TestPinTogglesAndUndoRedo covers "p", and that z/Set (not Push) correctly
// reverses and re-applies it.
func TestPinTogglesAndUndoRedo(t *testing.T) {
	d, app, _ := newAnnotatedTestDashboard(t, 80, 50)
	path := d.attention.Selected()

	press(app, d, 'p')
	if !d.annots.Get(path).Pinned {
		t.Fatal("expected Pinned after 'p'")
	}

	press(app, d, 'z')
	if d.annots.Get(path).Pinned {
		t.Error("expected Pinned cleared after undo")
	}

	press(app, d, 'Z')
	if !d.annots.Get(path).Pinned {
		t.Error("expected Pinned restored after redo")
	}
}

// TestUndoAndRedoNeverPushThemselves is the brief's central warning made
// concrete: "z と Z が Push を呼ぶと、取り消しそのものが履歴に積まれて往復から抜けられなくなる."
// Two priority bumps, two undos, and a third undo that must find nothing
// left — if z pushed its own reversal, this third press would instead
// "undo the undo" and bounce back to an intermediate value instead of
// stopping at the original.
func TestUndoAndRedoNeverPushThemselves(t *testing.T) {
	d, app, _ := newAnnotatedTestDashboard(t, 80, 50)
	path := d.attention.Selected()

	press(app, d, '>') // 0 -> 1
	press(app, d, '>') // 1 -> 2

	press(app, d, 'z') // back to 1
	press(app, d, 'z') // back to 0
	if got := d.annots.Get(path).Priority; got != 0 {
		t.Fatalf("after two undos, Priority = %d, want 0", got)
	}

	press(app, d, 'z') // nothing left to undo
	if got := d.annots.Get(path).Priority; got != 0 {
		t.Errorf("a third undo changed Priority to %d; z must not push its own reversal onto the stack", got)
	}

	press(app, d, 'Z') // 0 -> 1
	press(app, d, 'Z') // 1 -> 2
	if got := d.annots.Get(path).Priority; got != 2 {
		t.Fatalf("after two redos, Priority = %d, want 2", got)
	}

	press(app, d, 'Z') // nothing left to redo
	if got := d.annots.Get(path).Priority; got != 2 {
		t.Errorf("a third redo changed Priority to %d; Z must not push its own reversal onto the stack", got)
	}
}

// TestPriorityBumpsFollowTheSameRowAcrossAReorder is the regression test
// for a bug this task's own tmux verification caught: pressing ">"
// repeatedly bumped a DIFFERENT project each time, because promoting the
// cursor's row to the top of the re-sorted Attention list left the cursor's
// raw index pointing at whatever slid into its old slot next.
// reselectAfterEdit (app.go) is what keeps the cursor following the same
// path across the resort — this proves it end to end, not just that the
// method exists.
func TestPriorityBumpsFollowTheSameRowAcrossAReorder(t *testing.T) {
	d := newDashboard(multiAttentionSnapshot())
	store, err := annot.Open(t.TempDir())
	if err != nil {
		t.Fatalf("annot.Open: %v", err)
	}
	d.annots = store
	d.undo = NewUndoStack(undoStackLimit)

	screen := tcell.NewSimulationScreen("UTF-8")
	app := tview.NewApplication()
	app.SetScreen(screen)
	screen.SetSize(80, 50)
	d.wire(app)
	app.ForceDraw()

	if len(d.attention.rows) < 3 {
		t.Fatalf("test assumption broken: want at least 3 Attention rows, got %d", len(d.attention.rows))
	}
	press(app, d, 'j')
	press(app, d, 'j') // cursor now on the third (least recent) row
	path := d.attention.Selected()
	if path == "" {
		t.Fatal("expected a selected row after moving the cursor")
	}

	press(app, d, '>')
	press(app, d, '>')
	press(app, d, '>')

	all := d.annots.All()
	if len(all) != 1 {
		t.Fatalf("expected exactly one project annotated, got %d: %+v — a stale cursor bumped more than one", len(all), all)
	}
	if got := d.annots.Get(path).Priority; got != 3 {
		t.Errorf("Priority for %s after 3x '>' = %d, want 3 (clamped)", path, got)
	}
}

// TestSnoozeHidesFromAttentionAndUndoRestoresIt drives "s" — Attention's own
// local binding, wired through onSnooze (see panel_attention.go and
// newDashboard) rather than chromeKeys() — end to end: the prompt, the
// day-count parse, the resulting SnoozeUntil, its effect on Attention() via
// state.Snapshot.Attention's Snoozed filter, and undo reversing it.
func TestSnoozeHidesFromAttentionAndUndoRestoresIt(t *testing.T) {
	d, app, _ := newAnnotatedTestDashboard(t, 80, 50)
	path := d.attention.Selected()
	before := len(d.attention.rows)
	if before == 0 {
		t.Fatal("test assumption broken: Attention starts empty")
	}

	press(app, d, 's')
	if d.prompt == nil {
		t.Fatal("expected 's' to open the snooze prompt")
	}
	typeInto(app, d, "3")
	pressNamed(app, d, tcell.KeyEnter, tcell.ModNone)

	if d.prompt != nil {
		t.Error("prompt should have closed after Enter")
	}
	ann := d.annots.Get(path)
	now := time.Now().Unix()
	if !ann.Snoozed(now) {
		t.Fatalf("expected %s to be snoozed, got %+v", path, ann)
	}
	if want := now + 3*86400; ann.SnoozeUntil < want-5 || ann.SnoozeUntil > want+5 {
		t.Errorf("SnoozeUntil = %d, want approximately now + 3 days (%d)", ann.SnoozeUntil, want)
	}
	if got := len(d.attention.rows); got != before-1 {
		t.Errorf("Attention rows after snooze = %d, want %d (one hidden)", got, before-1)
	}

	press(app, d, 'z')
	if d.annots.Get(path).Snoozed(now) {
		t.Error("expected the snooze cleared after undo")
	}
	if got := len(d.attention.rows); got != before {
		t.Errorf("Attention rows after undo = %d, want %d (restored)", got, before)
	}
}

// TestSnoozeRejectsGarbageInput covers the brief's implicit contract for a
// small text input: a non-numeric or negative day count must not write
// anything rather than guessing at what was meant.
func TestSnoozeRejectsGarbageInput(t *testing.T) {
	d, app, _ := newAnnotatedTestDashboard(t, 80, 50)
	path := d.attention.Selected()

	press(app, d, 's')
	typeInto(app, d, "not-a-number")
	pressNamed(app, d, tcell.KeyEnter, tcell.ModNone)

	if got := d.annots.Get(path); got.Snoozed(time.Now().Unix()) {
		t.Errorf("garbage snooze input must not snooze anything, got %+v", got)
	}
}

// TestMemoSetsNoteAndUndoRedo covers "m": a one-line note, and that z/Z
// reverse and re-apply it the same as every other annotation edit.
func TestMemoSetsNoteAndUndoRedo(t *testing.T) {
	d, app, _ := newAnnotatedTestDashboard(t, 80, 50)
	path := d.attention.Selected()

	press(app, d, 'm')
	if d.prompt == nil {
		t.Fatal("expected 'm' to open the memo prompt")
	}
	typeInto(app, d, "check this")
	pressNamed(app, d, tcell.KeyEnter, tcell.ModNone)

	if got := d.annots.Get(path).Note; got != "check this" {
		t.Fatalf("Note = %q, want %q", got, "check this")
	}

	press(app, d, 'z')
	if got := d.annots.Get(path).Note; got != "" {
		t.Errorf("Note after undo = %q, want empty", got)
	}

	press(app, d, 'Z')
	if got := d.annots.Get(path).Note; got != "check this" {
		t.Errorf("Note after redo = %q, want %q", got, "check this")
	}
}

// TestQTypesIntoTheMemoPromptInsteadOfQuitting mirrors
// TestQTypesIntoTheFilterPromptInsteadOfQuitting (search_wiring_test.go)
// for the memo prompt this task adds — the brief's own requirement: "q typed
// into either lands as a character rather than quitting". It drives the
// real Application.Run loop so a regression that let q fall through to
// GlobalKeys would hang until its own timeout, then fail outright.
func TestQTypesIntoTheMemoPromptInsteadOfQuitting(t *testing.T) {
	d := newDashboard(attentionSnapshot())
	store, err := annot.Open(t.TempDir())
	if err != nil {
		t.Fatalf("annot.Open: %v", err)
	}
	d.annots = store
	d.undo = NewUndoStack(undoStackLimit)

	screen := tcell.NewSimulationScreen("UTF-8")
	app := tview.NewApplication()
	app.SetScreen(screen)
	screen.SetSize(80, 50)
	d.wire(app)

	done := make(chan error, 1)
	go func() { done <- app.Run() }()

	app.QueueEvent(tcell.NewEventKey(tcell.KeyRune, 'm', tcell.ModNone)) // open the memo prompt
	app.QueueEvent(tcell.NewEventKey(tcell.KeyRune, 'q', tcell.ModNone))
	app.QueueEvent(tcell.NewEventKey(tcell.KeyRune, 'k', tcell.ModNone))

	select {
	case err := <-done:
		t.Fatalf("Run() returned after typing q into the memo prompt (err=%v) — q quit instead of being typed", err)
	case <-time.After(300 * time.Millisecond):
	}

	var buffer string
	var isRunning bool
	app.QueueUpdate(func() {
		isRunning = d.app != nil
		if d.prompt != nil {
			buffer = string(d.prompt.buffer)
		}
	})
	if !isRunning {
		t.Error("dashboard lost its *tview.Application reference — app.Stop() must have run")
	}
	if buffer != "qk" {
		t.Errorf("memo prompt buffer = %q, want %q (q must insert a character, not quit)", buffer, "qk")
	}

	app.QueueEvent(tcell.NewEventKey(tcell.KeyEsc, 0, tcell.ModNone))
	app.Stop()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run() returned an error during cleanup: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run() did not return after Stop() during cleanup")
	}
}

// TestQTypesIntoTheSnoozePromptInsteadOfQuitting is the same proof for the
// snooze prompt (Attention's "s").
func TestQTypesIntoTheSnoozePromptInsteadOfQuitting(t *testing.T) {
	d := newDashboard(attentionSnapshot())
	store, err := annot.Open(t.TempDir())
	if err != nil {
		t.Fatalf("annot.Open: %v", err)
	}
	d.annots = store
	d.undo = NewUndoStack(undoStackLimit)

	screen := tcell.NewSimulationScreen("UTF-8")
	app := tview.NewApplication()
	app.SetScreen(screen)
	screen.SetSize(80, 50)
	d.wire(app)

	done := make(chan error, 1)
	go func() { done <- app.Run() }()

	app.QueueEvent(tcell.NewEventKey(tcell.KeyRune, 's', tcell.ModNone)) // open the snooze prompt
	app.QueueEvent(tcell.NewEventKey(tcell.KeyRune, 'q', tcell.ModNone))

	select {
	case err := <-done:
		t.Fatalf("Run() returned after typing q into the snooze prompt (err=%v) — q quit instead of being typed", err)
	case <-time.After(300 * time.Millisecond):
	}

	var buffer string
	var isRunning bool
	app.QueueUpdate(func() {
		isRunning = d.app != nil
		if d.prompt != nil {
			buffer = string(d.prompt.buffer)
		}
	})
	if !isRunning {
		t.Error("dashboard lost its *tview.Application reference — app.Stop() must have run")
	}
	if buffer != "q" {
		t.Errorf("snooze prompt buffer = %q, want %q (q must insert a character, not quit)", buffer, "q")
	}

	app.QueueEvent(tcell.NewEventKey(tcell.KeyEsc, 0, tcell.ModNone))
	app.Stop()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run() returned an error during cleanup: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run() did not return after Stop() during cleanup")
	}
}

// TestAnnotationHandlersAreNilSafeWithoutAStore guards the other half of
// the dashboard struct's own doc comment on annots/undo: every test in this
// package that builds a dashboard via newDashboard/newTestDashboard, never
// wiring a store (most of them), must not panic if one of these keys is
// pressed anyway.
func TestAnnotationHandlersAreNilSafeWithoutAStore(t *testing.T) {
	d, app, _ := newTestDashboard(t, 80, 50)
	for _, k := range []rune{'>', '<', 'p', 'm', 'z', 'Z', 's'} {
		press(app, d, k)
	}
}

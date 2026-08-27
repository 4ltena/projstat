package tui

import (
	"path/filepath"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/4ltena/projstat/internal/model"
	"github.com/4ltena/projstat/internal/session"
	"github.com/4ltena/projstat/internal/tui/state"
)

// spyFeed is a test-only Feed (feed.go's own interface) that records whether
// Refresh was called and lets a test hand snapshots to a dashboard directly,
// without any goroutine, network, or filesystem access. Every dashboard
// built via newDashboard leaves d.feed nil (see that field's own doc
// comment); tests in this file that exercise anything reading d.feed (the
// footer's Source() tag, reloadBoard, applyFeedSnapshot's own log line) set
// one of these first.
type spyFeed struct {
	source    string
	out       chan state.Snapshot
	refreshed int
	closed    bool
}

func newSpyFeed(source string) *spyFeed {
	return &spyFeed{source: source, out: make(chan state.Snapshot, 1)}
}

func (f *spyFeed) Snapshots() <-chan state.Snapshot { return f.out }
func (f *spyFeed) Refresh()                         { f.refreshed++ }
func (f *spyFeed) Source() string                   { return f.source }
func (f *spyFeed) Close() error                     { f.closed = true; return nil }

// wireTestDashboard is newTestDashboard (app_test.go) generalized to an
// arbitrary starting snapshot rather than always attentionSnapshot() — this
// file's own tests need specific, hand-controlled orderings to prove a
// reorder actually moves a row underneath a fixed cursor index.
func wireTestDashboard(t *testing.T, snap state.Snapshot, w, h int) (*dashboard, *tview.Application) {
	t.Helper()
	d := newDashboard(snap)
	screen := tcell.NewSimulationScreen("UTF-8")
	app := tview.NewApplication()
	app.SetScreen(screen)
	screen.SetSize(w, h)
	d.wire(app)
	app.ForceDraw()
	return d, app
}

// reorderTestProjects builds three OffTrack projects — the same
// SubStage+Signals combination attentionSnapshot's own first project uses
// (panel_test.go), proven by state's own TestBuildAttachesHealthAndSession
// to land at OffTrack — differing only in LastActivityUnix, all past
// health.ReviewStalledSeconds (30 days) so all three land at the exact same
// OffTrack severity and SortRows/SortRowsByRecency's severity tie-break
// falls through to recency: p1 (31 days stale, the least stale of the
// three) ranks first, p2, then p3 (33 days stale) last.
func reorderTestProjects(now int64) []model.Project {
	day := func(n int64) int64 { return now - n*86400 }
	mk := func(path string, staleDays int64) model.Project {
		return model.Project{
			Path: path, Name: path, Stage: model.StageCoding, SubStage: "⑤ 最終レビュー・マージ前",
			Signals: model.Signals{
				IsGitRepo: true, Branch: "feat/x", OnFeatureBranch: true,
				HasUpstream: true, Ahead: 1, LastActivityUnix: day(staleDays),
			},
		}
	}
	return []model.Project{
		mk("proj/p1", 31),
		mk("proj/p2", 32),
		mk("proj/p3", 33),
	}
}

const reorderTestNow = int64(1787000000)

// reorderTestSnapshot builds the reorderTestProjects fixture with a given
// annotation layer — nil for the initial [p1, p2, p3] order, or pinning p3
// to reorder it to [p3, p1, p2] — sharing every field but priority the two
// snapshots' rows would otherwise differ on, so the only thing that changed
// between "before" and "after" is the one row's Pinned flag.
func reorderTestSnapshot(annots map[string]model.Annotation) state.Snapshot {
	return state.Build(reorderTestProjects(reorderTestNow), nil, nil, annots, reorderTestNow)
}

// TestApplySnapshotKeepsTheFocusedPanelsCursorOnTheSameProjectAcrossReorder
// is item 1 of this task's own report, driven directly against applySnapshot
// (not a live tick): a pin promotes proj/p3 to the front of Attention's own
// order, pushing the cursor's originally-selected proj/p2 from index 1 to
// index 2. Without path-based reselection the cursor would stay at the fixed
// index 1 and silently land on proj/p3 instead — the exact shape of bug an
// earlier task shipped for a single keypress (see reselectAfterEdit's own
// doc comment), which a tick that fires every second without any keypress
// at all would otherwise repeat far more often.
func TestApplySnapshotKeepsTheFocusedPanelsCursorOnTheSameProjectAcrossReorder(t *testing.T) {
	before := reorderTestSnapshot(nil)
	d, app := wireTestDashboard(t, before, 80, 50)

	if got := d.attention.Selected(); got != "proj/p1" {
		t.Fatalf("fixture assumption broken: Attention cursor0 Selected() = %q, want proj/p1", got)
	}
	press(app, d, 'j')
	if got := d.attention.Selected(); got != "proj/p2" {
		t.Fatalf("fixture assumption broken after j: Selected() = %q, want proj/p2", got)
	}

	after := reorderTestSnapshot(map[string]model.Annotation{"proj/p3": {Pinned: true}})
	d.applySnapshot(after)
	app.ForceDraw()

	if got := d.attention.Selected(); got != "proj/p2" {
		t.Errorf("cursor followed the fixed index instead of the project: Selected() = %q, want proj/p2 (a pin reordered the list underneath it)", got)
	}
}

// TestApplySnapshotKeepsANonFocusedPanelsCursorTooAcrossReorder proves
// applySnapshot restores every rowLister panel's own position, not just
// whichever one is currently focused — the Projects panel's cursor is set
// while it has focus, then focus moves back to Attention before the
// snapshot is replaced, so this is genuinely exercising the non-focused
// path capturePositions/restorePositions exist for (see applySnapshot's own
// doc comment on why this is "every rowLister panel", not just Underlying).
func TestApplySnapshotKeepsANonFocusedPanelsCursorTooAcrossReorder(t *testing.T) {
	before := reorderTestSnapshot(nil)
	d, app := wireTestDashboard(t, before, 80, 50)

	d.layout.FocusIndex(2) // Projects
	app.ForceDraw()
	if got := d.projects.Selected(); got != "proj/p1" {
		t.Fatalf("fixture assumption broken: Projects cursor0 Selected() = %q, want proj/p1", got)
	}
	press(app, d, 'j')
	if got := d.projects.Selected(); got != "proj/p2" {
		t.Fatalf("fixture assumption broken after j: Projects Selected() = %q, want proj/p2", got)
	}

	d.layout.FocusIndex(1) // back to Attention — Projects is no longer Underlying
	app.ForceDraw()

	after := reorderTestSnapshot(map[string]model.Annotation{"proj/p3": {Pinned: true}})
	d.applySnapshot(after)
	app.ForceDraw()

	if got := d.projects.Selected(); got != "proj/p2" {
		t.Errorf("non-focused panel's cursor was not preserved across the reorder: Selected() = %q, want proj/p2", got)
	}
}

// TestReloadBoardStillPreservesTheCursorAcrossAReorder covers the exact
// regression this task's own brief calls out by name: "reloadBoard already
// has the bug this task multiplies... it replaces d.snap wholesale and
// never calls reselectAfterEdit." reloadBoard now goes through
// Feed.Refresh() (fire-and-forget — see reloadBoard's own doc comment), so
// what actually applies the resulting snapshot is applyFeedSnapshot, proven
// by the two tests above; this only confirms reloadBoard itself no longer
// bypasses that path silently by, say, writing to d.snap directly.
func TestReloadBoardStillPreservesTheCursorAcrossAReorder(t *testing.T) {
	before := reorderTestSnapshot(nil)
	d, app := wireTestDashboard(t, before, 80, 50)
	feed := newSpyFeed("local")
	d.feed = feed

	press(app, d, 'j') // proj/p2

	if err := d.reloadBoard(); err != nil {
		t.Fatalf("reloadBoard: %v", err)
	}
	if feed.refreshed != 1 {
		t.Fatalf("reloadBoard did not call Feed.Refresh: got %d calls", feed.refreshed)
	}

	after := reorderTestSnapshot(map[string]model.Annotation{"proj/p3": {Pinned: true}})
	d.applyFeedSnapshot(after)
	app.ForceDraw()

	if got := d.attention.Selected(); got != "proj/p2" {
		t.Errorf("Selected() = %q, want proj/p2 preserved across reloadBoard's own reorder", got)
	}
}

// TestApplyFeedSnapshotSkipsWhileAModalIsOpen is item 2 of this task's own
// report: the chosen fix is to skip applying a tick entirely while any
// modal has focus (search/filter prompt, help, palette, or confirm — all
// share d.layout.Modal() != nil), rather than re-resolving a confirm's row
// at Enter. This proves the general mechanism directly, independent of any
// one modal kind: d.snap must not move at all while help is open, and must
// catch up the moment it closes.
func TestApplyFeedSnapshotSkipsWhileAModalIsOpen(t *testing.T) {
	before := cmuxTestSnapshot("proj/before", false)
	d, app := wireTestDashboard(t, before, 80, 50)
	d.feed = newSpyFeed("local")

	d.openHelp()
	if d.layout.Modal() == nil {
		t.Fatal("openHelp did not set a modal — test assumption broken")
	}

	after := cmuxTestSnapshot("proj/after", false)
	d.applyFeedSnapshot(after)
	if len(d.snap.Rows) != 1 || d.snap.Rows[0].Path != "proj/before" {
		t.Fatalf("a tick was applied while a modal was open: rows = %+v", d.snap.Rows)
	}

	d.closeHelp()
	d.applyFeedSnapshot(after)
	app.ForceDraw()
	if len(d.snap.Rows) != 1 || d.snap.Rows[0].Path != "proj/after" {
		t.Fatalf("a tick was not applied once the modal closed: rows = %+v", d.snap.Rows)
	}
}

// TestConfirmedCmuxActionSurvivesATickWithoutDisturbingTheOpenModal is item
// 2 driven through a real confirm overlay end to end, using "O" (new
// workspace), which always confirms.
//
// openInCmux/newCmuxWorkspace/resumeInCmux's own onYes closures already
// capture row and its resolved path by value before Confirm is even called
// (see newCmuxWorkspace's own source), so these three actions were never at
// risk of literally running against a different path — what a tick left
// unguarded could still disturb is d.snap and d.confirm themselves while the
// overlay is up (a reordered Attention/Projects list, a log line, anything
// else redraw reads off d.snap every frame regardless of which panel has
// focus). This proves the modal-open tick is skipped outright: the confirm
// stays open, d.snap stays exactly as it was when "O" was pressed, and
// Enter still runs against that same, undisturbed state.
func TestConfirmedCmuxActionSurvivesATickWithoutDisturbingTheOpenModal(t *testing.T) {
	requireCmuxAvailable(t)
	dir := t.TempDir()
	d, app, calls := newCmuxTestDashboard(t, dir, false)
	d.feed = newSpyFeed("local")

	press(app, d, 'O')
	if d.confirm == nil {
		t.Fatal("O must open the confirm modal before doing anything")
	}
	if len(*calls) != 0 {
		t.Fatalf("runCmux called before confirming: %v", *calls)
	}

	stale := cmuxTestSnapshot(dir+"-renamed", false)
	d.applyFeedSnapshot(stale)

	if d.confirm == nil {
		t.Fatal("a tick must not close an open confirm modal")
	}
	if len(d.snap.Rows) != 1 || d.snap.Rows[0].Path != dir {
		t.Fatalf("a tick was applied while the confirm modal was open: rows = %+v", d.snap.Rows)
	}

	pressNamed(app, d, tcell.KeyEnter, tcell.ModNone)

	if d.confirm != nil {
		t.Error("Enter did not close the confirm modal")
	}
	if len(*calls) != 1 {
		t.Fatalf("runCmux called %d times, want 1: %v", len(*calls), *calls)
	}
	want := dir
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		want = resolved
	}
	found := false
	for _, arg := range (*calls)[0] {
		if arg == want {
			found = true
		}
	}
	if !found {
		t.Errorf("runCmux args = %v, want them to reference %q — the row Confirm opened against", (*calls)[0], want)
	}
}

// TestApplySnapshotKeepsSessionsCursorOnTheSameCWDAcrossReorder is Fix 1 of
// the final-review fix wave's own brief: rowLister — and so
// capturePositions/restorePositions before this fix — deliberately excluded
// Sessions, on the reasoning that it never sorts by annotation state, so its
// cursor "never goes stale this way." That is true for a single in-place
// annotation edit (reselectAfterEdit's own narrower case), but not for a
// live tick: sortSessions (state.go) ranks by session.Urgency then
// LastEventTS, both of which move on their own — a status transition or a
// new event — with zero keypress involved. cursorPanel (app.go) closes that
// gap by covering Sessions too, keyed by CWD rather than Path (see
// Sessions.Selected's own doc comment).
//
// This constructs the "before"/"after" Snapshots directly (bypassing
// state.Build) so the reorder is exact and hand-controlled, the same way
// reorderTestSnapshot controls Attention/Projects' reorder via a pin.
func TestApplySnapshotKeepsSessionsCursorOnTheSameCWDAcrossReorder(t *testing.T) {
	before := state.Snapshot{
		TakenAt: reorderTestNow,
		Sessions: []session.Session{
			{SID: "s1", CWD: "sess/s1", Status: session.Idle, Since: reorderTestNow, LastEventTS: reorderTestNow},
			{SID: "s2", CWD: "sess/s2", Status: session.Idle, Since: reorderTestNow, LastEventTS: reorderTestNow - 10},
			{SID: "s3", CWD: "sess/s3", Status: session.Idle, Since: reorderTestNow, LastEventTS: reorderTestNow - 20},
		},
	}
	d, app := wireTestDashboard(t, before, 80, 50)

	d.layout.FocusIndex(3) // Sessions
	app.ForceDraw()
	if got := d.sessions.Selected(); got != "sess/s1" {
		t.Fatalf("fixture assumption broken: Sessions cursor0 Selected() = %q, want sess/s1", got)
	}
	press(app, d, 'j')
	if got := d.sessions.Selected(); got != "sess/s2" {
		t.Fatalf("fixture assumption broken after j: Sessions Selected() = %q, want sess/s2", got)
	}

	// sess/s2 transitions to Running (session.Urgency ranks it ahead of
	// Idle), promoting it from index 1 to index 0 — the exact live-tick
	// reorder the old rowLister-only restore path could never catch for
	// Sessions.
	after := state.Snapshot{
		TakenAt: reorderTestNow + 1,
		Sessions: []session.Session{
			{SID: "s2", CWD: "sess/s2", Status: session.Running, Since: reorderTestNow, LastEventTS: reorderTestNow + 1},
			{SID: "s1", CWD: "sess/s1", Status: session.Idle, Since: reorderTestNow, LastEventTS: reorderTestNow},
			{SID: "s3", CWD: "sess/s3", Status: session.Idle, Since: reorderTestNow, LastEventTS: reorderTestNow - 20},
		},
	}
	d.applySnapshot(after)
	app.ForceDraw()

	if got := d.sessions.Selected(); got != "sess/s2" {
		t.Errorf("Sessions cursor followed the fixed index instead of the CWD: Selected() = %q, want sess/s2 (a tick reordered the list underneath it)", got)
	}
}

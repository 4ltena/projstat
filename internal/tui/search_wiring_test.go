package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/4ltena/projstat/internal/model"
	"github.com/4ltena/projstat/internal/tui/render"
	"github.com/4ltena/projstat/internal/tui/state"
)

// newTestDashboardWithSnapshot is newTestDashboard (app_test.go), but with
// the snapshot parameterized — needed for the one test below that requires
// two rows matching the same search term, which attentionSnapshot's own two
// fixture rows do not (only one of them contains "tools").
func newTestDashboardWithSnapshot(t *testing.T, snap state.Snapshot, w, h int) (*dashboard, *tview.Application, tcell.SimulationScreen) {
	t.Helper()
	d := newDashboard(snap)
	screen := tcell.NewSimulationScreen("UTF-8")
	app := tview.NewApplication()
	app.SetScreen(screen)
	screen.SetSize(w, h)
	d.wire(app)
	app.ForceDraw()
	return d, app, screen
}

// twoToolsSnapshot has two projects whose paths both contain "tools", built
// through the real state.Build the same way attentionSnapshot is (see
// panel_test.go's own doc comment on why: an OnFeatureBranch+Dirty project
// lands at AtRisk, which Active() keeps), so a search for "tools" here has
// two matches to cycle between with n/N.
func twoToolsSnapshot() state.Snapshot {
	const now = int64(1787000000)
	day := func(n int64) int64 { return now - n*86400 }
	projects := []model.Project{
		{
			Path: "tools/projstat", Name: "projstat", Stage: model.StageCoding, SubStage: "④ 実装中",
			Signals: model.Signals{
				IsGitRepo: true, Branch: "feat/x", OnFeatureBranch: true, Dirty: true,
				HasUpstream: true, LastActivityUnix: day(1),
			},
		},
		{
			Path: "tools/airouter", Name: "airouter", Stage: model.StageCoding, SubStage: "④ 実装中",
			Signals: model.Signals{
				IsGitRepo: true, Branch: "feat/y", OnFeatureBranch: true, Dirty: true,
				HasUpstream: true, LastActivityUnix: day(2),
			},
		},
	}
	return state.Build(projects, nil, nil, nil, now)
}

// typeInto presses each rune of s through handleKey via the same press()
// helper every other wiring test in this package uses (app_test.go) —
// exactly the path a user typing into the search/filter prompt goes
// through.
func typeInto(app *tview.Application, d *dashboard, s string) {
	for _, r := range s {
		press(app, d, r)
	}
}

// countOfN extracts N from a list Title() of the form "[k] Name  x of N".
func countOfN(t *testing.T, title string) int {
	t.Helper()
	idx := strings.LastIndex(title, " of ")
	if idx < 0 {
		t.Fatalf("Title() = %q, want it to contain \" of N\"", title)
	}
	n := 0
	for _, r := range title[idx+len(" of "):] {
		if r < '0' || r > '9' {
			break
		}
		n = n*10 + int(r-'0')
	}
	return n
}

// TestSlashSearchJumpsWithoutChangingProjectsCount is the core distinction
// this task exists to prove: "/" highlights and jumps, but Projects' own
// "X of N" — specifically N, the total — must not shrink, neither while
// composing nor after Enter confirms it.
func TestSlashSearchJumpsWithoutChangingProjectsCount(t *testing.T) {
	d, app, _ := newTestDashboard(t, 80, 50)
	press(app, d, '2') // focus Projects

	wantN := countOfN(t, d.projects.Title())
	if wantN == 0 {
		t.Fatal("fixture has no projects to search; test is meaningless")
	}

	press(app, d, '/')
	typeInto(app, d, "tools")
	if got := countOfN(t, d.projects.Title()); got != wantN {
		t.Errorf("Title() while composing a search = %q, N=%d, want N unchanged at %d", d.projects.Title(), got, wantN)
	}

	pressNamed(app, d, tcell.KeyEnter, tcell.ModNone)
	if got := countOfN(t, d.projects.Title()); got != wantN {
		t.Errorf("Title() after confirming a search = %q, N=%d, want N unchanged at %d", d.projects.Title(), got, wantN)
	}
}

// TestCtrlSFilterActuallyRemovesRows is the other half: Filter, unlike
// Search, must shrink Projects' own N once the filter term is confirmed.
func TestCtrlSFilterActuallyRemovesRows(t *testing.T) {
	d, app, _ := newTestDashboard(t, 80, 50)
	press(app, d, '2') // focus Projects

	before := countOfN(t, d.projects.Title())
	if before < 2 {
		t.Fatalf("fixture has fewer than 2 projects (N=%d); test cannot show a real narrowing", before)
	}

	pressNamed(app, d, tcell.KeyCtrlS, tcell.ModCtrl)
	typeInto(app, d, "tools")
	pressNamed(app, d, tcell.KeyEnter, tcell.ModNone)

	after := countOfN(t, d.projects.Title())
	if after >= before {
		t.Errorf("Title() after confirming a filter = %q (N=%d), want N < %d (filtering removes rows)", d.projects.Title(), after, before)
	}
	if after != 1 {
		t.Errorf("Title() after filtering on \"tools\" = %q, want exactly the one project whose path contains \"tools\"", d.projects.Title())
	}
}

// TestFilteredPanelFrameTitleMatchesItsOwnFrameContent is the regression
// test for a real bug a tmux run at 80 columns caught (see
// setPanelContent's own updated doc comment in app.go): the border drawn on
// screen must show the row count for the SAME frame its content reflects,
// never the previous frame's. This is deliberately checked off the actual
// *tview.TextView's own GetTitle() — what setPanelContent really drew —
// rather than d.projects.Title() directly, because the latter reads the
// struct after ForceDraw has already run Render() and so cannot see an
// ordering bug between SetTitle and Render inside setPanelContent at all.
func TestFilteredPanelFrameTitleMatchesItsOwnFrameContent(t *testing.T) {
	d, app, _ := newTestDashboard(t, 80, 50)
	press(app, d, '2') // focus Projects

	pressNamed(app, d, tcell.KeyCtrlS, tcell.ModCtrl)
	typeInto(app, d, "tools")
	pressNamed(app, d, tcell.KeyEnter, tcell.ModNone)

	drawnTitle := d.views[d.projects.Key()].GetTitle()
	structTitle := d.projects.Title()
	if drawnTitle != structTitle {
		t.Errorf("the drawn frame title = %q, but Projects.Title() (this same frame's real count) = %q — the border is showing a stale frame", drawnTitle, structTitle)
	}
	if got := countOfN(t, drawnTitle); got != 1 {
		t.Errorf("drawn frame title = %q, want it to already reflect the filtered count of 1", drawnTitle)
	}
}

// TestConfirmedSearchTurnsTheFrameCyanAndEnablesNAndCapitalN covers the
// rest of the brief's own spec for "/": after Enter, n/N become live and
// the panel's own frame turns cyan — checked as an actual screen color, the
// same way TestNumberKeysMoveFocusAndHighlightTheFocusedFrame in
// app_test.go checks green.
func TestConfirmedSearchTurnsTheFrameCyanAndEnablesNAndCapitalN(t *testing.T) {
	d, app, screen := newTestDashboardWithSnapshot(t, twoToolsSnapshot(), 80, 50)
	offsets := panelRowOffsets(49, 4)
	projectsRow := offsets[1] // Projects is panel index 1 (the "[2]" panel)

	press(app, d, '2')
	if color := borderColorAt(screen, 0, projectsRow); color == tcell.ColorAqua {
		t.Fatal("Projects' frame is already cyan before any search started")
	}

	press(app, d, '/')
	typeInto(app, d, "tools")
	if color := borderColorAt(screen, 0, projectsRow); color == tcell.ColorAqua {
		t.Error("Projects' frame turned cyan while still composing — the brief says this happens only after Enter (確定後)")
	}

	pressNamed(app, d, tcell.KeyEnter, tcell.ModNone)
	if color := borderColorAt(screen, 0, projectsRow); color != tcell.ColorAqua {
		t.Errorf("Projects' frame color after confirming a search = %v, want cyan (tcell.ColorAqua)", color)
	}

	if got := len(d.projects.search.Matches); got != 2 {
		t.Fatalf("fixture search for \"tools\" matched %d rows, want 2 (both project paths contain it) — test setup is wrong", got)
	}

	firstCursor := d.projects.cursor
	press(app, d, 'n')
	secondCursor := d.projects.cursor
	if secondCursor == firstCursor {
		t.Error("n did not move the cursor to the next match after a confirmed search")
	}
	press(app, d, 'n') // wraps back to the first match
	if d.projects.cursor != firstCursor {
		t.Errorf("n past the last match should wrap: cursor = %d, want %d", d.projects.cursor, firstCursor)
	}
	press(app, d, 'N') // wraps backward to the last match
	if d.projects.cursor != secondCursor {
		t.Errorf("N should wrap backward to the last match: cursor = %d, want %d", d.projects.cursor, secondCursor)
	}
}

// TestEscCancelsAnInProgressSearch covers Esc from composing: the search is
// gone entirely (not merely unconfirmed), and normal j/k navigation and the
// ordinary status bar both come back.
func TestEscCancelsAnInProgressSearch(t *testing.T) {
	d, app, screen := newTestDashboard(t, 80, 50)
	offsets := panelRowOffsets(49, 4)
	projectsRow := offsets[1]

	press(app, d, '2')
	press(app, d, '/')
	typeInto(app, d, "tools")
	pressNamed(app, d, tcell.KeyEsc, tcell.ModNone)

	if d.projects.searching {
		t.Error("Esc during composing left the panel's search state active")
	}
	if color := borderColorAt(screen, 0, projectsRow); color == tcell.ColorAqua {
		t.Error("Projects' frame is still cyan after Esc canceled the search")
	}
	statusRow := screenLines(screen)[49]
	if strings.Contains(statusRow, "matches for") {
		t.Errorf("status bar after Esc = %q, want the ordinary keybinding hints, not a search status", statusRow)
	}
}

// TestEscDuringASearchLeavesAConfirmedFilterAlone covers the first half of
// Esc's dual duty on Projects (see panel_projects.go's escHandler): with a
// confirmed filter narrowing the rows and a search running on top of it,
// Esc must clear only the search — the filter, and the row count it
// produced, must be untouched.
func TestEscDuringASearchLeavesAConfirmedFilterAlone(t *testing.T) {
	d, app, _ := newTestDashboard(t, 80, 50)
	press(app, d, '2') // focus Projects

	pressNamed(app, d, tcell.KeyCtrlS, tcell.ModCtrl)
	typeInto(app, d, "tools")
	pressNamed(app, d, tcell.KeyEnter, tcell.ModNone)
	filteredN := countOfN(t, d.projects.Title())
	if filteredN == 0 {
		t.Fatal("filtering on \"tools\" left no rows; test cannot show the filter survives Esc")
	}

	press(app, d, '/')
	typeInto(app, d, "tools")
	pressNamed(app, d, tcell.KeyEnter, tcell.ModNone)
	if !d.projects.searching {
		t.Fatal("search did not confirm; test setup is wrong")
	}

	pressNamed(app, d, tcell.KeyEsc, tcell.ModNone)

	if d.projects.searching {
		t.Error("Esc left the search active instead of clearing it")
	}
	if d.projects.filter != "tools" {
		t.Errorf("Esc during a search cleared the filter too: filter = %q, want %q", d.projects.filter, "tools")
	}
	if got := countOfN(t, d.projects.Title()); got != filteredN {
		t.Errorf("Title() after Esc during a search = %q, want N still %d (the filter, not the search)", d.projects.Title(), filteredN)
	}
}

// TestEscClearsAConfirmedFilterWhenNotSearching covers the second half: the
// coordinator's own finding was that confirming Ctrl+S with an empty buffer
// already clears a filter, but nothing makes that discoverable, and Esc —
// the key a user actually reaches for — did nothing once a filter was
// confirmed and no search was running. This is the fix: Esc now clears it,
// and the row count reverts to the unfiltered total in the same frame.
func TestEscClearsAConfirmedFilterWhenNotSearching(t *testing.T) {
	d, app, _ := newTestDashboard(t, 80, 50)
	press(app, d, '2') // focus Projects
	unfilteredN := countOfN(t, d.projects.Title())

	pressNamed(app, d, tcell.KeyCtrlS, tcell.ModCtrl)
	typeInto(app, d, "tools")
	pressNamed(app, d, tcell.KeyEnter, tcell.ModNone)
	if d.projects.filter != "tools" {
		t.Fatalf("filter did not confirm; test setup is wrong (filter = %q)", d.projects.filter)
	}
	if got := countOfN(t, d.projects.Title()); got == unfilteredN {
		t.Fatalf("filtering on \"tools\" did not change N (%d); test cannot show Esc reverses it", unfilteredN)
	}

	pressNamed(app, d, tcell.KeyEsc, tcell.ModNone)

	if d.projects.filter != "" {
		t.Errorf("filter after Esc = %q, want cleared", d.projects.filter)
	}
	if got := countOfN(t, d.projects.Title()); got != unfilteredN {
		t.Errorf("Title() after Esc cleared the filter = %q, want N back to %d", d.projects.Title(), unfilteredN)
	}
}

// TestProjectsEscDescriptionCoversBothDuties guards a review finding: the
// previous fix rewrote Esc's Handler on Projects to escHandler (clear a
// search, or a filter when no search is running) but left its Description
// as the shared "clear search" panel_list.go's searchBindings declares for
// every other panel — so the ? screen, the one place a user would look to
// learn Esc now also clears a confirmed filter here, told them the wrong
// thing. Projects' own entry must say more; the other three panels must
// keep the original, single-duty text panel_list.go declares.
func TestProjectsEscDescriptionCoversBothDuties(t *testing.T) {
	descOf := func(bs BindingSet) string {
		for _, b := range bs {
			if MatchKey(b, "Esc") {
				return b.Description
			}
		}
		return ""
	}

	got := descOf(NewProjects().Bindings())
	if got == "clear search" || !strings.Contains(got, "filter") {
		t.Errorf("Projects' Esc description = %q, want it to mention the filter duty too", got)
	}

	for _, bs := range []BindingSet{NewAttention().Bindings(), NewSessions().Bindings(), NewTasks().Bindings()} {
		if got := descOf(bs); got != "clear search" {
			t.Errorf("a panel with no filter should keep the shared description, got %q", got)
		}
	}
}

// TestFooterStaysExactlyTheGivenWidthWithJapaneseInput covers the brief's
// own width rule (render.Width, not bytes or runes — the board renders
// Japanese from real project documents) for the one new render surface this
// task adds: the footer while composing a search and while a confirmed
// search's status line is showing, both of which now carry arbitrary typed
// text instead of a fixed set of "key:description" fields.
func TestFooterStaysExactlyTheGivenWidthWithJapaneseInput(t *testing.T) {
	d, app, _ := newTestDashboard(t, 80, 50)
	press(app, d, '2')

	press(app, d, '/')
	typeInto(app, d, "tools")
	// projstat is a real Japanese-first codebase; its own current-state
	// documents are Japanese, which is exactly the input this line must
	// survive without corrupting a full-width rune (see render.Pad's own
	// doc comment on why truncation never splits one).
	for _, r := range "日本語プロジェクト管理ボードの検索窓文言テキスト" {
		press(app, d, r)
	}
	for _, w := range []int{80, 40, 20, 10, 3, 1} {
		if got := render.Width(d.footerText(w)); got != w {
			t.Errorf("footerText(%d) while composing = %d columns wide, want exactly %d", w, got, w)
		}
	}

	pressNamed(app, d, tcell.KeyEnter, tcell.ModNone)
	for _, w := range []int{80, 40, 20, 10, 3, 1} {
		if got := render.Width(d.footerText(w)); got != w {
			t.Errorf("footerText(%d) after confirming = %d columns wide, want exactly %d", w, got, w)
		}
	}
}

// searchReorderTestProjects builds three OffTrack projects sharing
// reorderTestProjects' own SubStage+Signals shape (tick_wiring_test.go;
// state's own TestBuildAttachesHealthAndSession proves it lands at
// OffTrack), named so a "keep" search matches exactly two of the three
// (keep-a, keep-b) and excludes the third (skip) — reorderTestProjects' own
// p1/p2/p3 names give no term that isolates two rows this way.
func searchReorderTestProjects(now int64) []model.Project {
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
		mk("proj/keep-a", 31),
		mk("proj/skip", 32),
		mk("proj/keep-b", 33),
	}
}

// searchReorderTestSnapshot is reorderTestSnapshot (tick_wiring_test.go)
// over searchReorderTestProjects: nil for the initial [keep-a, skip,
// keep-b] order, or pinning keep-b to reorder it to [keep-b, keep-a, skip].
func searchReorderTestSnapshot(annots map[string]model.Annotation) state.Snapshot {
	return state.Build(searchReorderTestProjects(reorderTestNow), nil, nil, annots, reorderTestNow)
}

// TestApplySnapshotResyncsAConfirmedSearchAcrossAReorder is Fix 2 of the
// final-review fix wave's own brief: a confirmed search's Matches/Current
// freeze indexes into whatever SearchRows() returned at Enter.
// applyFeedSnapshot's own modal skip protects an in-progress search (the
// prompt is still open, which counts as a modal) but not a confirmed one —
// confirming clears the modal, so every tick after that point runs
// applySnapshot normally, and a reorder leaves n/N (Search.Row() ->
// Matches[Current]) jumping to whatever row now sits at the stale index, an
// arbitrary, likely unrelated row, with the footer's own (X of N) frozen at
// the confirm-time value.
func TestApplySnapshotResyncsAConfirmedSearchAcrossAReorder(t *testing.T) {
	before := searchReorderTestSnapshot(nil)
	d, app := wireTestDashboard(t, before, 80, 50)

	press(app, d, '/')
	typeInto(app, d, "keep")
	pressNamed(app, d, tcell.KeyEnter, tcell.ModNone)

	if !d.attention.SearchConfirmed() {
		t.Fatal("fixture assumption broken: search on \"keep\" did not confirm")
	}
	if got := d.attention.search.Matches; len(got) != 2 {
		t.Fatalf("fixture assumption broken: search on \"keep\" matched %v, want 2 rows (keep-a, keep-b)", got)
	}
	if got := d.attention.Selected(); got != "proj/keep-a" {
		t.Fatalf("fixture assumption broken: confirmed search cursor landed on %q, want proj/keep-a (the first match)", got)
	}

	press(app, d, 'n') // second match: proj/keep-b
	if got := d.attention.Selected(); got != "proj/keep-b" {
		t.Fatalf("fixture assumption broken after n: Selected() = %q, want proj/keep-b", got)
	}

	// Pin proj/keep-b to the front of Attention's own order — the same
	// reorder mechanism reorderTestSnapshot uses: [keep-a, skip, keep-b] ->
	// [keep-b, keep-a, skip].
	after := searchReorderTestSnapshot(map[string]model.Annotation{"proj/keep-b": {Pinned: true}})
	d.applySnapshot(after)
	app.ForceDraw()

	if got := d.attention.Selected(); got != "proj/keep-b" {
		t.Fatalf("cursor did not survive the reorder by row identity (Fix 1): Selected() = %q, want proj/keep-b", got)
	}

	rows := d.attention.rowsFor(d.snap)
	matches := d.attention.search.Matches
	if len(matches) != 2 {
		t.Fatalf("Search.Matches after reorder = %v, want 2 entries (still keep-a and keep-b)", matches)
	}
	seen := map[string]bool{}
	for _, idx := range matches {
		if idx < 0 || idx >= len(rows) {
			t.Fatalf("Search.Matches after reorder = %v, want indices within [0,%d) of the CURRENT rows", matches, len(rows))
		}
		seen[rows[idx].Path] = true
	}
	if !seen["proj/keep-a"] || !seen["proj/keep-b"] {
		t.Errorf("Search.Matches after reorder = %v, resolving against current rows to %v, want them to still resolve to proj/keep-a and proj/keep-b (not stale pre-reorder indices)", matches, seen)
	}

	current := d.attention.search.Current
	if current < 0 || current >= len(matches) {
		t.Fatalf("Search.Current after reorder = %d, out of range for Matches %v", current, matches)
	}
	if got := rows[matches[current]].Path; got != "proj/keep-b" {
		t.Errorf("Search.Current after reorder resolves to %q, want proj/keep-b (n/N must continue from the cursor's own row, not jump back to Matches[0])", got)
	}

	// resyncSearch must not fight Fix 1's own cursor placement: the cursor
	// stays on proj/keep-b (restorePositions' own doing), not wherever
	// Matches[0] happens to be.
	if got := d.attention.Selected(); got != "proj/keep-b" {
		t.Errorf("Selected() after resync = %q, want proj/keep-b — resyncSearch must not move the cursor itself", got)
	}
}

// TestQTypesIntoTheFilterPromptInsteadOfQuitting is the test this task
// exists to add: proof that app.go's "focused context claims first" key
// routing really does let a text-owning context shadow a normally-global
// key. It drives the real Application.Run loop (not just handleKey's
// return value, the same reason TestQAndCtrlCBothQuit in app_test.go does
// for the positive case) so a regression that made q fall through to
// GlobalKeys and quit would make this test hang until its own timeout
// fires, then fail outright — it can never pass by accident.
func TestQTypesIntoTheFilterPromptInsteadOfQuitting(t *testing.T) {
	d := newDashboard(attentionSnapshot())
	screen := tcell.NewSimulationScreen("UTF-8")
	app := tview.NewApplication()
	app.SetScreen(screen)
	screen.SetSize(80, 50)
	d.wire(app)

	done := make(chan error, 1)
	go func() { done <- app.Run() }()

	app.QueueEvent(tcell.NewEventKey(tcell.KeyCtrlS, 0, tcell.ModCtrl)) // open the filter prompt
	app.QueueEvent(tcell.NewEventKey(tcell.KeyRune, 'q', tcell.ModNone))
	app.QueueEvent(tcell.NewEventKey(tcell.KeyRune, 'z', tcell.ModNone))

	select {
	case err := <-done:
		t.Fatalf("Run() returned after typing q (and z) into the filter prompt (err=%v) — q quit the application instead of being typed into it", err)
	case <-time.After(300 * time.Millisecond):
		// Still running, as it must be: q and z are text, not the quit key,
		// while the filter prompt holds modal focus.
	}

	// Read the prompt's buffer safely: QueueUpdate runs f on the same
	// goroutine Run()'s own event loop (and so handleKey) runs on, so this
	// cannot race with the QueueEvent-driven key handling above — see
	// tview.Application.QueueUpdate's own doc comment.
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
	if buffer != "qz" {
		t.Errorf("filter prompt buffer = %q, want %q (q must insert a character, not quit)", buffer, "qz")
	}

	// Clean up: close the prompt and stop the application ourselves so the
	// goroutine above does not leak past this test.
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

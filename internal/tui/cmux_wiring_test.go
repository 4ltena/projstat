package tui

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/4ltena/projstat/internal/model"
	"github.com/4ltena/projstat/internal/session"
	"github.com/4ltena/projstat/internal/tui/state"
)

// cmuxTestSnapshot builds one project that qualifies for Attention() (the
// default-focused panel) — the exact same OffTrack-producing SubStage and
// Signals combination attentionSnapshot's own first project uses
// (panel_test.go, itself proven by state's own
// TestBuildAttachesHealthAndSession) — optionally carrying one live session,
// so d.attention.Selected() resolves to path without switching focus first.
func cmuxTestSnapshot(path string, withSession bool) state.Snapshot {
	const now = int64(1787000000)
	const staleActivity = now - 37*86400 // stale enough to land at OffTrack, matching attentionSnapshot's own first project
	projects := []model.Project{
		{
			Path: path, Name: "testproj", Stage: model.StageCoding, SubStage: "⑤ 最終レビュー・マージ前",
			Signals: model.Signals{
				IsGitRepo: true, Branch: "feat/x", OnFeatureBranch: true,
				HasUpstream: true, Ahead: 1, LastActivityUnix: staleActivity,
			},
		},
	}
	var sessions map[string][]session.Session
	if withSession {
		sessions = map[string][]session.Session{
			path: {{SID: "abc-123", CWD: path, Status: session.Running, Since: now, LastEventTS: now}},
		}
	}
	return state.Build(projects, sessions, nil, nil, now)
}

// newCmuxTestDashboard is newTestDashboard (app_test.go) over
// cmuxTestSnapshot, with d.runCmux replaced by a recorder rather than
// cmuxlink.Run — see runCmux's own doc comment on the dashboard struct: a
// wiring test must never execute the real cmux binary, cmuxlink's own
// doc comment says so explicitly, and cmux genuinely is on PATH on the
// machine these tests run on.
func newCmuxTestDashboard(t *testing.T, path string, withSession bool) (d *dashboard, app *tview.Application, calls *[][]string) {
	t.Helper()
	d = newDashboard(cmuxTestSnapshot(path, withSession))
	var recorded [][]string
	d.runCmux = func(args []string) error {
		recorded = append(recorded, args)
		return nil
	}
	screen := tcell.NewSimulationScreen("UTF-8")
	app = tview.NewApplication()
	app.SetScreen(screen)
	screen.SetSize(80, 30)
	d.wire(app)
	app.ForceDraw()
	if d.attention.Selected() != path {
		t.Fatalf("fixture did not land on Attention: Selected() = %q, want %q", d.attention.Selected(), path)
	}
	return d, app, &recorded
}

// requireCmuxAvailable skips a test outright rather than passing vacuously
// when cmux is not on this machine's PATH — o/O/r are only ever registered
// behind cmuxlink.Available() (see chromeKeys in app.go), so a machine
// without cmux would otherwise silently exercise nothing.
func requireCmuxAvailable(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("cmux"); err != nil {
		t.Skip("cmux not on PATH; skipping cmux wiring test")
	}
}

// TestOpenInCmuxRunsDirectlyWithoutConfirming covers "o": it must call
// runCmux exactly once, with OpenArgs' own shape, and it must never open the
// confirm modal — NeedsConfirmation("open in cmux") is false, matching the
// safety table this task's own brief gives ("only moves focus").
func TestOpenInCmuxRunsDirectlyWithoutConfirming(t *testing.T) {
	requireCmuxAvailable(t)
	dir := t.TempDir()
	d, app, calls := newCmuxTestDashboard(t, dir, false)

	press(app, d, 'o')

	if d.confirm != nil {
		t.Error("o must never open the confirm modal")
	}
	if len(*calls) != 1 {
		t.Fatalf("runCmux called %d times, want 1: %v", len(*calls), *calls)
	}
	// resolveProjectPath (app.go) resolves symlinks — on macOS t.TempDir()
	// itself lands under /var, a symlink to /private/var, so the expected
	// value here must go through the same resolution or the comparison
	// below is comparing two spellings of the same directory.
	want := dir
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		want = resolved
	}
	got := (*calls)[0]
	if len(got) != 1 || got[0] != want {
		t.Errorf("openInCmux built %v, want the bare-path OpenArgs shape [%q]", got, want)
	}
}

// TestOpenInCmuxDoesNothingForTheBoardsOwnWorkspace covers rule #3 this
// task's own brief sets out as non-negotiable — "the board must not focus
// its own workspace" — using the mechanism selfWorkspacePath's own doc
// comment describes: the board process's own working directory, compared
// against the selected row's path, whenever CMUX_WORKSPACE_ID is set (as
// cmux sets it in every terminal it owns).
func TestOpenInCmuxDoesNothingForTheBoardsOwnWorkspace(t *testing.T) {
	requireCmuxAvailable(t)
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("CMUX_WORKSPACE_ID", "11111111-1111-1111-1111-111111111111")

	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		resolved = dir
	}
	d, app, calls := newCmuxTestDashboard(t, resolved, false)

	press(app, d, 'o')

	if len(*calls) != 0 {
		t.Errorf("runCmux called for the board's own workspace: %v", *calls)
	}
}

// TestNewCmuxWorkspaceConfirmsThenRuns covers "O": pressing it must open the
// confirm modal without calling runCmux yet (NeedsConfirmation("new
// workspace") defaults to true — absent from modal.go's own unconfirmed
// map), Esc must cancel without ever calling runCmux, and Enter on a fresh
// press must run exactly the one command NewWorkspaceArgs builds.
func TestNewCmuxWorkspaceConfirmsThenRuns(t *testing.T) {
	requireCmuxAvailable(t)
	dir := t.TempDir()
	d, app, calls := newCmuxTestDashboard(t, dir, false)

	press(app, d, 'O')
	if d.confirm == nil {
		t.Fatal("O must open the confirm modal before doing anything")
	}
	if len(*calls) != 0 {
		t.Fatalf("runCmux called before confirming: %v", *calls)
	}

	pressNamed(app, d, tcell.KeyEsc, tcell.ModNone)
	if d.confirm != nil {
		t.Error("esc must close the confirm modal")
	}
	if len(*calls) != 0 {
		t.Errorf("esc must never run the command: %v", *calls)
	}

	press(app, d, 'O')
	pressNamed(app, d, tcell.KeyEnter, tcell.ModNone)

	if d.confirm != nil {
		t.Error("enter must close the confirm modal")
	}
	if len(*calls) != 1 {
		t.Fatalf("runCmux called %d times after confirming, want 1: %v", len(*calls), *calls)
	}
	got := (*calls)[0]
	if got[0] != "new-workspace" || !containsArg(got, dir) {
		t.Errorf("new workspace built %v, want a new-workspace call for %s", got, dir)
	}
}

// TestResumeSessionIsANoOpWithoutALiveSession covers "r" on a project with
// no open session: there is nothing for cmuxlink.ResumeArgs to resume, and
// this package has no separate "past conversation" list to fall back to
// (see this task's own report) — so it must do nothing at all, not even
// open the confirm modal.
func TestResumeSessionIsANoOpWithoutALiveSession(t *testing.T) {
	requireCmuxAvailable(t)
	d, app, _ := newTestDashboard(t, 80, 30)
	if d.attention.Selected() == "" {
		t.Fatal("fixture has no selected row")
	}

	press(app, d, 'r')

	if d.confirm != nil {
		t.Error("r must not confirm a project with no live session")
	}
}

// TestResumeSessionConfirmsThenRuns covers "r" against a project with a live
// session: it must confirm (NeedsConfirmation("resume session") defaults to
// true), and once confirmed must run cmuxlink.ResumeArgs' own command,
// carrying the session's SID.
func TestResumeSessionConfirmsThenRuns(t *testing.T) {
	requireCmuxAvailable(t)
	dir := t.TempDir()
	d, app, calls := newCmuxTestDashboard(t, dir, true)

	press(app, d, 'r')
	if d.confirm == nil {
		t.Fatal("r must confirm before resuming")
	}
	if len(*calls) != 0 {
		t.Fatalf("runCmux called before confirming: %v", *calls)
	}

	pressNamed(app, d, tcell.KeyEnter, tcell.ModNone)

	if len(*calls) != 1 {
		t.Fatalf("runCmux called %d times after confirming, want 1: %v", len(*calls), *calls)
	}
	got := (*calls)[0]
	if !containsArg(got, "abc-123") {
		t.Errorf("resume built %v, missing the session id", got)
	}
	for _, a := range got {
		if strings.Contains(a, ";") || strings.Contains(a, "$(") {
			t.Errorf("argument %q looks like a shell fragment", a)
		}
	}
}

// TestCmuxKeysAreAbsentWithoutCmux covers "when cmux is absent": o, O, and r
// must not be registered at all — not merely refusing to act — so the
// bottom bar, the ? screen, and the command palette (all generated from
// chromeKeys(), per allBindingScopes in app.go) never advertise a key that
// cannot work. PATH is hidden behind a directory with nothing in it, rather
// than trusting cmuxlink.Available() in isolation, so this exercises the
// exact same lookup chromeKeys() itself performs.
func TestCmuxKeysAreAbsentWithoutCmux(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	d := newDashboard(state.Snapshot{})
	for _, b := range d.chromeKeys() {
		for _, k := range b.Keys {
			if k == "o" || k == "O" || k == "r" {
				t.Errorf("key %q is registered even though cmux is not on PATH", k)
			}
		}
	}
}

// TestCmuxKeysAreAbsentWithNoCmuxFlag is TestCmuxKeysAreAbsentWithoutCmux's
// sibling for the other half of chromeKeys()' guard: -no-cmux (tui_cmd.go's
// Options.NoCmux, threaded into d.noCmux by Run) must suppress o/O/r even
// when cmux genuinely is on PATH, not just when it happens to be absent —
// this is Fix 3 of the final-review fix wave's own brief: the flag was
// parsed, documented ("do not offer the cmux integration even when cmux is
// on PATH"), and stored, but chromeKeys()'s guard checked only
// cmuxlink.Available(), so the flag did nothing and the CLI's own -help
// output was false.
func TestCmuxKeysAreAbsentWithNoCmuxFlag(t *testing.T) {
	requireCmuxAvailable(t)
	d := newDashboard(state.Snapshot{})
	d.noCmux = true
	for _, b := range d.chromeKeys() {
		for _, k := range b.Keys {
			if k == "o" || k == "O" || k == "r" {
				t.Errorf("key %q is registered even though d.noCmux is true (cmux is on PATH)", k)
			}
		}
	}
}

// TestHandleKeyClearsAStaleFlash is Fix 6 of the final-review fix wave's own
// brief: d.flash (the footer's own cmux-error message) previously cleared
// only on the next cmux *success* — a single failure left it frozen in the
// footer for the rest of the session, or until cmux happened to succeed
// again, silently defeating footerLine's own priority order (prompt ->
// search status -> flash -> StatusBar), which otherwise guarantees ? never
// drops off the bar. This proves the chosen fix directly: any real keypress
// clears a stale flash, deterministically, with no wall clock involved.
func TestHandleKeyClearsAStaleFlash(t *testing.T) {
	d := newDashboard(state.Snapshot{})
	d.flash = "cmux: boom"

	d.handleKey(tcell.NewEventKey(tcell.KeyRune, 'j', tcell.ModNone))

	if d.flash != "" {
		t.Errorf("d.flash after an ordinary keypress = %q, want cleared", d.flash)
	}
}

// TestCmuxFailureFlashShowsForItsOwnFrameThenClearsOnTheNextKeypress covers
// both halves this fix must get right together: a cmux failure triggered by
// this same keypress must still land in d.flash and the drawn footer for
// this frame (handleKey's own new clear-at-top-of-function must not erase a
// failure its own Handler sets moments later in the same invocation), and a
// completely unrelated keypress afterward must clear it.
func TestCmuxFailureFlashShowsForItsOwnFrameThenClearsOnTheNextKeypress(t *testing.T) {
	requireCmuxAvailable(t)
	dir := t.TempDir()
	d := newDashboard(cmuxTestSnapshot(dir, false))
	d.runCmux = func([]string) error { return fmt.Errorf("boom") }
	screen := tcell.NewSimulationScreen("UTF-8")
	app := tview.NewApplication()
	app.SetScreen(screen)
	screen.SetSize(80, 30)
	d.wire(app)
	app.ForceDraw()
	if d.attention.Selected() != dir {
		t.Fatalf("fixture did not land on Attention: Selected() = %q, want %q", d.attention.Selected(), dir)
	}

	press(app, d, 'o') // open in cmux — never confirms, runs runCmuxLogged directly

	if d.flash == "" || !strings.Contains(d.flash, "boom") {
		t.Fatalf("d.flash after a failing cmux call = %q, want it to mention the error", d.flash)
	}
	if got := d.footerText(80); !strings.Contains(got, "boom") {
		t.Errorf("footerText() for the frame the failure happened in = %q, want it to show the flash", got)
	}

	press(app, d, 'j') // an unrelated, harmless keypress

	if d.flash != "" {
		t.Errorf("d.flash after the next keypress = %q, want cleared", d.flash)
	}
	if got := d.footerText(80); strings.Contains(got, "boom") {
		t.Errorf("footerText() after the next keypress = %q, want the stale flash gone", got)
	}
}

func containsArg(args []string, want string) bool {
	for _, a := range args {
		if a == want || strings.Contains(a, want) {
			return true
		}
	}
	return false
}

package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// TestHelpScreenAndChromeKeysCanBothDeclareQuestionMark guards the concern
// the task brief calls out explicitly: helpScreen's own Bindings() declares
// "?" (to close the screen) in the same key chromeKeys() declares "?" in (to
// open it). BindingSet.Validate only rejects a key declared twice *within
// one scope* — these are two different BindingSets, each its own scope — so
// both must validate cleanly on their own, the same way Esc already means
// something different to the prompt than it means to a list panel's
// confirmed-search clear.
func TestHelpScreenAndChromeKeysCanBothDeclareQuestionMark(t *testing.T) {
	h := newHelpScreen(func() {}, func(int) {})
	if err := h.Bindings().Validate(); err != nil {
		t.Errorf("helpScreen.Bindings().Validate() = %v, want nil", err)
	}

	d := newDashboard(attentionSnapshot())
	if err := d.chromeKeys().Validate(); err != nil {
		t.Errorf("chromeKeys().Validate() = %v, want nil", err)
	}

	foundOnHelp, foundOnChrome := false, false
	for _, b := range h.Bindings() {
		if MatchKey(b, "?") {
			foundOnHelp = true
		}
	}
	for _, b := range d.chromeKeys() {
		if MatchKey(b, "?") {
			foundOnChrome = true
		}
	}
	if !foundOnHelp || !foundOnChrome {
		t.Errorf("want \"?\" declared in both scopes, got help=%v chrome=%v", foundOnHelp, foundOnChrome)
	}
}

// TestQuestionMarkOpensHelpWithBindingsTheBarHides is the wiring-level
// version of help_test.go's TestHelpIncludesBindingsHiddenFromTheBar: a real
// dashboard, a real key press, and a real binding that genuinely exists in
// this package — n/N/Esc, declared by every side panel via
// list.searchBindings (panel_list.go) with DisplayOnScreen left false — is
// what proves ? is correct rather than decorative, not a synthetic fixture.
func TestQuestionMarkOpensHelpWithBindingsTheBarHides(t *testing.T) {
	d, app, screen := newTestDashboard(t, 80, 50)
	statusRow := func() string { return screenLines(screen)[49] }

	if strings.Contains(statusRow(), "next match") {
		t.Fatal(`status bar unexpectedly already shows "next match" — test assumption broken`)
	}

	press(app, d, '?')
	full := strings.Join(screenLines(screen), "\n")
	if !strings.Contains(full, "next match") {
		t.Errorf("the ? screen must list bindings the bottom bar hides (DisplayOnScreen: false); got no \"next match\":\n%s", full)
	}
	for _, want := range []string{"Local", "Global", "Navigation", "quit", "keybindings"} {
		if !strings.Contains(full, want) {
			t.Errorf("? screen missing %q:\n%s", want, full)
		}
	}
}

// TestHelpScreenClosesOnEscQuestionMarkOrQ covers every documented way out
// (the task brief: "Esc と ? と q で閉じる"), each reopened fresh so one
// close key's side effects cannot mask another's.
func TestHelpScreenClosesOnEscQuestionMarkOrQ(t *testing.T) {
	boardShowing := func(screen tcell.SimulationScreen) bool {
		return strings.Contains(screenLines(screen)[0], "[1] Attention")
	}

	closers := []struct {
		name  string
		press func(app *tview.Application, d *dashboard)
	}{
		{"Esc", func(app *tview.Application, d *dashboard) { pressNamed(app, d, tcell.KeyEsc, tcell.ModNone) }},
		{"?", func(app *tview.Application, d *dashboard) { press(app, d, '?') }},
		{"q", func(app *tview.Application, d *dashboard) { press(app, d, 'q') }},
	}
	for _, c := range closers {
		t.Run(c.name, func(t *testing.T) {
			d, app, screen := newTestDashboard(t, 80, 50)
			if !boardShowing(screen) {
				t.Fatal("board not showing before ? was ever pressed — test assumption broken")
			}

			press(app, d, '?')
			if boardShowing(screen) {
				t.Fatal("? did not open the help screen")
			}

			c.press(app, d)
			if !boardShowing(screen) {
				t.Errorf("%s did not close the help screen", c.name)
			}
			if d.helpOpen {
				t.Errorf("%s closed the screen visually but left d.helpOpen true", c.name)
			}
		})
	}
}

// TestHelpScreenIsModalAndDoesNotLeakKeysToThePanelBeneath is the other half
// of the task brief's own framing: "while it is open it should own the
// keys, and the panels beneath must not act on them." j/k are bound on both
// the help screen (scroll) and every side panel (move the cursor) — if
// modal routing were broken, j/k while help is open would move Attention's
// cursor as a side effect, exactly the silent-shadowing failure
// BindingSet.Validate exists to catch within one scope, except here it
// would be a routing bug across scopes instead.
func TestHelpScreenIsModalAndDoesNotLeakKeysToThePanelBeneath(t *testing.T) {
	d, app, _ := newTestDashboard(t, 80, 50)
	before := d.attention.Selected()

	press(app, d, '?')
	press(app, d, 'j')
	press(app, d, 'j')
	pressNamed(app, d, tcell.KeyEsc, tcell.ModNone)

	if got := d.attention.Selected(); got != before {
		t.Errorf("Attention's selection changed from %q to %q while help was open — j leaked through the modal", before, got)
	}
}

// TestAtToggleShowsAndHidesTheLogPanel covers "@": a fresh board's log
// carries the one honest startup event (see newDashboard's own doc comment
// on d.log.Add), and toggling @ must reveal it, then hide it again.
func TestAtToggleShowsAndHidesTheLogPanel(t *testing.T) {
	d, app, screen := newTestDashboard(t, 80, 50)
	if strings.Contains(strings.Join(screenLines(screen), "\n"), "loaded") {
		t.Fatal("log panel content visible before @ was ever pressed — test assumption broken")
	}

	press(app, d, '@')
	if !d.logVisible {
		t.Fatal("@ did not set logVisible")
	}
	full := strings.Join(screenLines(screen), "\n")
	if !strings.Contains(full, "loaded") {
		t.Errorf("@ should reveal the log panel with its startup entry, got:\n%s", full)
	}

	press(app, d, '@')
	if d.logVisible {
		t.Error("a second @ should hide the log panel again")
	}
}

// TestSearchConfirmedIsLogged is the "search or filter being applied" real
// event the task's own framing calls out as honest to log at this stage
// (see startSearch's onConfirm call to d.log.Add).
func TestSearchConfirmedIsLogged(t *testing.T) {
	d, app, _ := newTestDashboard(t, 80, 50)

	press(app, d, '/')
	typeInto(app, d, "tools")
	pressNamed(app, d, tcell.KeyEnter, tcell.ModNone)

	found := false
	for _, line := range d.log.Lines(200) {
		if strings.Contains(line, "search") && strings.Contains(line, "tools") {
			found = true
		}
	}
	if !found {
		t.Errorf("confirming a search should add a log entry mentioning it, got %v", d.log.Lines(200))
	}
}

// TestQClosesHelpInsteadOfQuittingTheApp drives the real Application.Run
// loop (the same technique TestQAndCtrlCBothQuit in app_test.go uses) to
// prove the actual precedence, not just handleKey's return value: while the
// help screen holds Layout's modal focus, q must reach its own Bindings()
// first (handleKey's "focused context claims first" routing) and close the
// screen — GlobalKeys' quit only fires on the next q, once help is closed.
func TestQClosesHelpInsteadOfQuittingTheApp(t *testing.T) {
	d := newDashboard(attentionSnapshot())
	screen := tcell.NewSimulationScreen("UTF-8")
	app := tview.NewApplication()
	app.SetScreen(screen)
	screen.SetSize(80, 50)
	d.wire(app)

	done := make(chan error, 1)
	go func() { done <- app.Run() }()

	app.QueueEvent(tcell.NewEventKey(tcell.KeyRune, '?', tcell.ModNone))
	app.QueueEvent(tcell.NewEventKey(tcell.KeyRune, 'q', tcell.ModNone))

	select {
	case err := <-done:
		t.Fatalf("Run() returned (err=%v) after q while help was open — q should close help, not quit", err)
	case <-time.After(200 * time.Millisecond):
		// still running, as expected: the first q closed help rather than
		// falling through to GlobalKeys.
	}

	app.QueueEvent(tcell.NewEventKey(tcell.KeyRune, 'q', tcell.ModNone))
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run() returned an error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run() did not return after the second q — help's own q should have closed the screen, letting this one quit")
	}
}

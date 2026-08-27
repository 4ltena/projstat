package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// TestColonOpensThePaletteOverlay is the wiring-level proof that ":" reaches
// dashboard.openPalette at all, and that the overlay it builds is populated
// from real bindings rather than an empty scaffold — "quit" (GlobalKeys) and
// "keybindings" (chromeKeys' own "?") both appear unfiltered.
func TestColonOpensThePaletteOverlay(t *testing.T) {
	d, app, screen := newTestDashboard(t, 80, 50)
	boardShowing := func() bool { return strings.Contains(screenLines(screen)[0], "[1] Attention") }
	if !boardShowing() {
		t.Fatal("board not showing before : was ever pressed — test assumption broken")
	}

	press(app, d, ':')
	if d.palette == nil {
		t.Fatal(": did not open the palette")
	}
	// Only the first paletteMaxRows entries of ~38 total are on screen
	// unfiltered (the box scrolls, like every side panel, rather than
	// growing past the terminal) — "quit" and "keybindings" both declare
	// early enough (GlobalKeys, then chromeKeys()) to land in that window;
	// "reload board" (extraKeys(), declared after chromeKeys()) does not,
	// and is covered on its own, post-filter, by
	// TestPaletteListsAndRunsAKeylessAction below.
	full := strings.Join(screenLines(screen), "\n")
	for _, want := range []string{"Command Palette", "quit", "keybindings"} {
		if !strings.Contains(full, want) {
			t.Errorf("palette overlay missing %q:\n%s", want, full)
		}
	}
}

// TestPaletteNarrowsAsYouType drives FilterPalette through real keystrokes:
// typing a fragment must shrink both d.palette.filtered and what is actually
// drawn on screen, not just the in-memory list.
func TestPaletteNarrowsAsYouType(t *testing.T) {
	d, app, screen := newTestDashboard(t, 80, 50)
	press(app, d, ':')

	before := len(d.palette.filtered)
	if before < 2 {
		t.Fatalf("unfiltered palette has only %d entries — test needs at least 2 to prove narrowing", before)
	}

	typeInto(app, d, "reload")
	if len(d.palette.filtered) != 1 {
		t.Fatalf("after typing \"reload\": filtered = %d entries, want exactly 1, got %+v", len(d.palette.filtered), d.palette.filtered)
	}
	if got := d.palette.filtered[0].Label; got != "reload board" {
		t.Errorf("filtered entry = %q, want %q", got, "reload board")
	}

	full := strings.Join(screenLines(screen), "\n")
	if !strings.Contains(full, "reload board") {
		t.Errorf("narrowed palette should still show the one match on screen:\n%s", full)
	}
	// "keybindings" is not a fair marker here: footerText's own bottom bar
	// (StatusBar, via globalBarKeys) shows "?:keybindings" on every frame
	// regardless of the palette, the same way it keeps showing regardless
	// of the help screen being open — see footerText's own doc comment.
	// "focus panel 1" (chromeKeys(), unfiltered-only) has no such leak.
	if strings.Contains(full, "focus panel") {
		t.Errorf("narrowed palette should no longer show a non-matching entry:\n%s", full)
	}
}

// TestPaletteEscClosesWithoutRunningAnything covers the cancel path: Esc
// must tear the overlay down and touch nothing else.
func TestPaletteEscClosesWithoutRunningAnything(t *testing.T) {
	d, app, screen := newTestDashboard(t, 80, 50)
	press(app, d, ':')
	typeInto(app, d, "keybindings")

	pressNamed(app, d, tcell.KeyEsc, tcell.ModNone)

	if d.palette != nil {
		t.Error("Esc did not close the palette")
	}
	if d.helpOpen {
		t.Error("Esc ran the highlighted entry instead of merely cancelling")
	}
	if !strings.Contains(screenLines(screen)[0], "[1] Attention") {
		t.Error("board should be showing again once the palette is closed")
	}
}

// TestPaletteEnterRunsTheHighlightedEntryAndCloses proves Enter means "run
// this", not "confirm this text as a search term" (the search/filter
// prompt's own meaning for Enter, which palette.Bindings() deliberately
// overrides — see palette.go's own doc comment): narrowing to the single
// "keybindings" entry and pressing Enter must actually open the help
// screen, and the palette itself must already be gone by the time it does.
func TestPaletteEnterRunsTheHighlightedEntryAndCloses(t *testing.T) {
	d, app, _ := newTestDashboard(t, 80, 50)
	press(app, d, ':')
	typeInto(app, d, "keybindings")
	if len(d.palette.filtered) != 1 {
		t.Fatalf("query should narrow to exactly the \"keybindings\" entry, got %+v", d.palette.filtered)
	}

	pressNamed(app, d, tcell.KeyEnter, tcell.ModNone)

	if d.palette != nil {
		t.Error("Enter should have closed the palette")
	}
	if !d.helpOpen {
		t.Error("running \"keybindings\" from the palette should have opened the help screen")
	}
	if d.layout.Modal() != d.help {
		t.Errorf("Modal() = %v, want the help screen to now hold modal focus", d.layout.Modal())
	}
}

// TestPaletteListsAndRunsAKeylessAction is the palette's whole reason to
// exist, driven end to end: "reload board" (extraKeys, app.go) is declared
// with no Keys at all, so it is unreachable by any keypress except through
// the palette. This confirms it is listed, that it is shown with no key
// column, and that running it from the palette has the real, observable
// effect reloadBoard promises: asking d.feed to refresh right now and
// logging that it asked.
//
// Task 22 changed what reloadBoard actually does — it now delegates to
// Feed.Refresh(), which is fire-and-forget by the interface's own design
// (see feed.go's doc comment on Feed: the source of truth is push-based,
// through Snapshots(), not a synchronous pull) — so this no longer asserts
// that d.snap changed synchronously the way the old d.reload closure let it.
// Whether a fresh snapshot actually lands is applyFeedSnapshot's own
// contract, covered directly in feed_test.go.
func TestPaletteListsAndRunsAKeylessAction(t *testing.T) {
	d, app, _ := newTestDashboard(t, 80, 50)

	press(app, d, ':')
	typeInto(app, d, "reload")
	if len(d.palette.filtered) != 1 {
		t.Fatalf("filtered = %+v, want exactly the one keyless action", d.palette.filtered)
	}
	entry := d.palette.filtered[0]
	if entry.Label != "reload board" {
		t.Fatalf("Label = %q, want %q", entry.Label, "reload board")
	}
	if len(entry.Keys) != 0 {
		t.Errorf("Keys = %v, want none — an action with a real key is not what this test is proving", entry.Keys)
	}

	feed := newSpyFeed("local")
	d.feed = feed

	pressNamed(app, d, tcell.KeyEnter, tcell.ModNone)

	if d.palette != nil {
		t.Error("running the keyless action should have closed the palette")
	}
	if feed.refreshed != 1 {
		t.Fatalf("running \"reload board\" should have called Feed.Refresh exactly once, got %d calls", feed.refreshed)
	}
	found := false
	for _, line := range d.log.Lines(200) {
		if strings.Contains(line, "reload requested") {
			found = true
		}
	}
	if !found {
		t.Errorf("running the keyless action should have logged it, got %v", d.log.Lines(200))
	}
}

// TestColonDoesNothingWhileHelpIsAlreadyOpen guards the modal-collision case
// openPalette's own d.layout.Modal() != nil check exists for: ":" is bound
// in chromeKeys(), which is still consulted while help holds focus (help's
// own Bindings() does not claim ":", and helpScreen does not implement
// textInput), so without that guard the palette would silently steal modal
// focus out from under an already-open overlay.
func TestColonDoesNothingWhileHelpIsAlreadyOpen(t *testing.T) {
	d, app, _ := newTestDashboard(t, 80, 50)

	press(app, d, '?')
	if !d.helpOpen {
		t.Fatal("? did not open help — test assumption broken")
	}

	press(app, d, ':')
	if d.palette != nil {
		t.Error(": opened the palette on top of an already-open help screen")
	}
	if !d.helpOpen {
		t.Error(": closed help as a side effect of failing to open the palette")
	}
}

// TestPaletteCanActuallyQuit drives the real Application.Run loop (the same
// technique app_test.go's TestQAndCtrlCBothQuit and help_wiring_test.go's
// TestQClosesHelpInsteadOfQuittingTheApp use) to prove withQuitHandler's own
// reason to exist: GlobalKeys' "quit" entry has a nil Handler by
// construction (handleKey's own GlobalKeys loop stops the application
// directly rather than through Binding.Handler — see context.go's doc
// comment), so without withQuitHandler, running "quit" from the palette
// would silently do nothing at all.
func TestPaletteCanActuallyQuit(t *testing.T) {
	d := newDashboard(attentionSnapshot())
	screen := tcell.NewSimulationScreen("UTF-8")
	app := tview.NewApplication()
	app.SetScreen(screen)
	screen.SetSize(80, 50)
	d.wire(app)

	done := make(chan error, 1)
	go func() { done <- app.Run() }()

	app.QueueEvent(tcell.NewEventKey(tcell.KeyRune, ':', tcell.ModNone))
	for _, r := range "quit" {
		app.QueueEvent(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	app.QueueEvent(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))

	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run() returned an error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run() did not return after running \"quit\" from the palette")
	}
}

package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/4ltena/projstat/internal/tui/render"
)

// newTestDashboard builds a dashboard wired to a sized SimulationScreen and
// draws the first frame. tcell's simscreen resets its size to 80x25 inside
// Init() (called by SetScreen), so SetSize must run after SetScreen, not
// before — the opposite order silently draws at the wrong size.
func newTestDashboard(t *testing.T, w, h int) (*dashboard, *tview.Application, tcell.SimulationScreen) {
	t.Helper()
	d := newDashboard(attentionSnapshot())
	screen := tcell.NewSimulationScreen("UTF-8")
	app := tview.NewApplication()
	app.SetScreen(screen)
	screen.SetSize(w, h)
	d.wire(app)
	app.ForceDraw()
	return d, app, screen
}

// press simulates one keypress the way app.go's own SetInputCapture wiring
// receives it, then redraws — the same two steps Application.Run's event
// loop performs when SetInputCapture consumes an event (see handleKey's own
// doc comment).
func press(app *tview.Application, d *dashboard, key rune) {
	d.handleKey(tcell.NewEventKey(tcell.KeyRune, key, tcell.ModNone))
	app.ForceDraw()
}

func pressNamed(app *tview.Application, d *dashboard, key tcell.Key, mod tcell.ModMask) {
	d.handleKey(tcell.NewEventKey(key, 0, mod))
	app.ForceDraw()
}

// screenLines renders a SimulationScreen's current contents as one string
// per row, for substring assertions against what a viewer would actually
// see.
func screenLines(screen tcell.SimulationScreen) []string {
	cells, w, h := screen.GetContents()
	lines := make([]string, h)
	for y := 0; y < h; y++ {
		var b strings.Builder
		for x := 0; x < w; x++ {
			c := cells[y*w+x]
			if len(c.Runes) > 0 {
				b.WriteRune(c.Runes[0])
			} else {
				b.WriteRune(' ')
			}
		}
		lines[y] = b.String()
	}
	return lines
}

// borderColorAt returns the foreground color tview drew at (x, y) — used to
// tell a green (focused) frame from a default-colored one directly off the
// screen, rather than off the dashboard's own idea of what has focus.
func borderColorAt(screen tcell.SimulationScreen, x, y int) tcell.Color {
	cells, w, _ := screen.GetContents()
	fg, _, _ := cells[y*w+x].Style.Decompose()
	return fg
}

// panelRowOffsets mirrors the same division redraw() uses, so a test can
// find where the Nth stacked side panel starts without duplicating the
// arithmetic by hand.
func panelRowOffsets(total, n int) []int {
	heights := splitEvenly(total, n)
	offsets := make([]int, n)
	sum := 0
	for i, h := range heights {
		offsets[i] = sum
		sum += h
	}
	return offsets
}

// TestFourPanelsAndMainAreDrawnAtEightyColumns covers the base layout: four
// framed side panels stacked on the left, a reflecting main panel on the
// right, and — checked directly off the screen rather than trusted from the
// width arithmetic alone — no gap and no overlap where they meet.
func TestFourPanelsAndMainAreDrawnAtEightyColumns(t *testing.T) {
	d, _, screen := newTestDashboard(t, 80, 50)
	lines := screenLines(screen)

	if len(lines) != 50 || len([]rune(lines[0])) != 80 {
		t.Fatalf("screen = %dx%d, want 80x50", len([]rune(lines[0])), len(lines))
	}

	row0 := lines[0]
	for _, want := range []string{"[1] Attention", "Detail"} {
		if !strings.Contains(row0, want) {
			t.Errorf("row 0 = %q, want it to contain %q", row0, want)
		}
	}

	sideWidth := d.layout.SideWidth(80)
	sideRight := []rune(row0)[sideWidth-1]
	mainLeft := []rune(row0)[sideWidth]
	if sideRight != '┐' || mainLeft != '┌' {
		t.Errorf("row 0 columns %d/%d = %q/%q, want adjoining top-right/top-left corners with no gap",
			sideWidth-1, sideWidth, sideRight, mainLeft)
	}

	// Every one of the four side panel titles must appear somewhere on
	// screen, and the panels must be stacked with no vertical gap: each
	// panel's bottom border row is immediately followed by the next
	// panel's top border row.
	offsets := panelRowOffsets(49, 4) // 50 rows minus the 1-row status bar
	titles := []string{"[1] Attention", "[2] Projects", "[3] Sessions", "[4] Tasks"}
	for i, title := range titles {
		row := lines[offsets[i]]
		if !strings.Contains(row, title) {
			t.Errorf("row %d = %q, want it to contain %q", offsets[i], row, title)
		}
		if i > 0 {
			prevBottom := lines[offsets[i]-1]
			if !strings.HasPrefix(prevBottom, "└") {
				t.Errorf("row %d (panel %d's bottom border) = %q, want it to start with └ immediately above panel %d", offsets[i]-1, i, prevBottom, i+1)
			}
		}
	}

	// The status bar occupies exactly the last row.
	if got := lines[49]; strings.TrimRight(got, " ") == "" {
		t.Error("the status bar row is blank, want it to carry the focused panel's keys")
	}
}

// TestNumberKeysMoveFocusAndHighlightTheFocusedFrame covers 1-4: each
// selects the matching side panel, and only that panel's frame is drawn in
// green — checked as an actual screen color, not as the dashboard's
// internal focus index.
func TestNumberKeysMoveFocusAndHighlightTheFocusedFrame(t *testing.T) {
	d, app, screen := newTestDashboard(t, 80, 50)
	offsets := panelRowOffsets(49, 4)

	for n := 1; n <= 4; n++ {
		press(app, d, rune('0'+n))
		if got := d.layout.FocusedIndex(); got != n-1 {
			t.Fatalf("after pressing %d: FocusedIndex() = %d, want %d", n, got, n-1)
		}
		for i := 0; i < 4; i++ {
			color := borderColorAt(screen, 0, offsets[i])
			wantFocused := i == n-1
			isGreen := color == tcell.ColorGreen
			if isGreen != wantFocused {
				t.Errorf("after pressing %d: panel %d border color = %v, wantFocused=%v", n, i+1, color, wantFocused)
			}
		}
	}
}

// TestZeroKeyFocusesMain covers "0", this task's own addition to
// chromeKeys(): reachability_test.go's TestEveryDeclaredKeyIsReachable
// already proves "0" is not a dead key (it walks chromeKeys() via
// allBindingScopes()), but that only proves the key is *declared*
// reachably, not that its Handler actually does what it says — this drives
// a real keypress through d.handleKey the same way every other test in this
// file does (see press/pressNamed above) and checks the resulting focus
// directly off d.layout, the same source of truth
// TestNumberKeysMoveFocusAndHighlightTheFocusedFrame already reads.
func TestZeroKeyFocusesMain(t *testing.T) {
	d, app, _ := newTestDashboard(t, 80, 50)

	// Focus a side panel first so "0" moving focus to Main is an observable
	// change, not a no-op against whatever newDashboard happened to start
	// on.
	press(app, d, '2')
	if got := d.layout.Focused().Key(); got != d.projects.Key() {
		t.Fatalf("test setup: Focused().Key() = %q after pressing 2, want %q", got, d.projects.Key())
	}

	press(app, d, '0')
	if got := d.layout.Focused().Key(); got != d.main.Key() {
		t.Errorf("after pressing 0: Focused().Key() = %q, want %q (main)", got, d.main.Key())
	}
}

// TestTabAndBacktabCycleAndWrap covers both directions of panel cycling,
// including the wrap at each end — Backtab, not Shift+Tab: tcell rewrites
// Tab+ModShift into KeyBacktab and clears the shift bit, so this is the
// event a real Shift+Tab keypress actually produces.
func TestTabAndBacktabCycleAndWrap(t *testing.T) {
	d, app, screen := newTestDashboard(t, 80, 50)
	offsets := panelRowOffsets(49, 4)

	wantFocusedGreen := func(t *testing.T, idx int) {
		t.Helper()
		for i := 0; i < 4; i++ {
			isGreen := borderColorAt(screen, 0, offsets[i]) == tcell.ColorGreen
			if isGreen != (i == idx) {
				t.Errorf("panel %d green=%v, want %v (focus index %d)", i+1, isGreen, i == idx, idx)
			}
		}
	}

	// Starts on Attention (index 0).
	wantFocusedGreen(t, 0)

	for want := 1; want <= 3; want++ {
		pressNamed(app, d, tcell.KeyTab, tcell.ModNone)
		if got := d.layout.FocusedIndex(); got != want {
			t.Fatalf("Tab: FocusedIndex() = %d, want %d", got, want)
		}
		wantFocusedGreen(t, want)
	}

	// One more Tab from the last panel wraps back to the first.
	pressNamed(app, d, tcell.KeyTab, tcell.ModNone)
	if got := d.layout.FocusedIndex(); got != 0 {
		t.Fatalf("Tab from the last panel: FocusedIndex() = %d, want 0 (wrap)", got)
	}
	wantFocusedGreen(t, 0)

	// Backtab from the first panel wraps back to the last.
	pressNamed(app, d, tcell.KeyBacktab, tcell.ModNone)
	if got := d.layout.FocusedIndex(); got != 3 {
		t.Fatalf("Backtab from the first panel: FocusedIndex() = %d, want 3 (wrap)", got)
	}
	wantFocusedGreen(t, 3)
}

// TestCursorMovesAndTheMainPanelReflectsIt is the core lazygit-feel
// assertion: j/k move the focused side panel's cursor, and the main panel's
// content changes to match — with the panel switch itself proving Main
// holds no selection of its own, since it must pick up whatever the newly
// focused panel currently has selected rather than remembering Attention's.
func TestCursorMovesAndTheMainPanelReflectsIt(t *testing.T) {
	d, app, screen := newTestDashboard(t, 80, 50)

	mainText := func() string { return strings.Join(screenLines(screen), "\n") }

	if !strings.Contains(mainText(), "waiting on a merge decision for 37 days") {
		t.Fatalf("initial main panel does not show the first attention row's detail:\n%s", mainText())
	}

	press(app, d, 'j')
	after := mainText()
	if strings.Contains(after, "waiting on a merge decision for 37 days") {
		t.Error("main panel still shows the first row's detail after j — it did not follow the cursor")
	}
	if !strings.Contains(after, "uncommitted work on feat/x for 20 days") {
		t.Errorf("main panel did not switch to the second attention row's detail:\n%s", after)
	}

	// Both fixture rows also pass Active()'s filter, so Projects' own
	// cursor starts on whichever one Active() (pinned/priority/recency —
	// see state.SortRowsByRecency) sorts first; this test does not assume
	// which, since that ordering is not this test's concern and has already
	// changed once. detailFingerprint maps a row's path to the one
	// substring in its Detail block that identifies it uniquely.
	detailFingerprint := map[string]string{
		"tools/projstat": "waiting on a merge decision for 37 days",
		"school/atrisk":  "uncommitted work on feat/x for 20 days",
	}
	otherPath := map[string]string{
		"tools/projstat": "school/atrisk",
		"school/atrisk":  "tools/projstat",
	}

	// Switch focus to Projects (panel 2). If Main carried its own selection
	// instead of reflecting whichever panel now has focus, it would still
	// show school/atrisk (Attention's row after the j above) regardless of
	// what Projects' own cursor is on.
	press(app, d, '2')
	firstPath := d.projects.Selected()
	firstWant, ok := detailFingerprint[firstPath]
	if !ok {
		t.Fatalf("Projects panel's initial selection = %q, not one of the two fixture rows", firstPath)
	}
	viaProjects := mainText()
	if !strings.Contains(viaProjects, firstWant) {
		t.Errorf("main panel did not switch to Projects' own selection (%s):\n%s", firstPath, viaProjects)
	}

	// Move Projects' own cursor (now focused) and confirm Main tracks that
	// move too, conclusively ruling out the first switch having been a
	// one-off snapshot rather than a live reflection.
	press(app, d, 'j')
	secondPath := otherPath[firstPath]
	secondWant := detailFingerprint[secondPath]
	viaProjectsMoved := mainText()
	if strings.Contains(viaProjectsMoved, firstWant) {
		t.Errorf("main panel did not follow Projects' own cursor moving (still showing %s):\n%s", firstPath, viaProjectsMoved)
	}
	if !strings.Contains(viaProjectsMoved, secondWant) {
		t.Errorf("main panel did not switch to Projects' second row (%s):\n%s", secondPath, viaProjectsMoved)
	}
}

// TestScreenModeCyclesThroughRealLayouts drives +/- against the real
// screen, not just VisibleSides/ShowMain in isolation (screenmode_test.go
// already covers those as pure functions): Normal shows all four side
// panels plus Detail, Half narrows to the focused side panel plus Detail,
// Full shows only the focused panel alone, and _ walks the same cycle
// backwards.
func TestScreenModeCyclesThroughRealLayouts(t *testing.T) {
	d, app, screen := newTestDashboard(t, 80, 50)
	text := func() string { return strings.Join(screenLines(screen), "\n") }

	allTitles := []string{"[1] Attention", "[2] Projects", "[3] Sessions", "[4] Tasks", "Detail"}
	for _, title := range allTitles {
		if !strings.Contains(text(), title) {
			t.Fatalf("Normal mode: screen does not contain %q:\n%s", title, text())
		}
	}

	press(app, d, '+')
	if d.mode != ScreenHalf {
		t.Fatalf("mode = %v, want half", d.mode)
	}
	half := text()
	if !strings.Contains(half, "[1] Attention") || !strings.Contains(half, "Detail") {
		t.Errorf("half mode: want the focused panel and Detail, got:\n%s", half)
	}
	for _, hidden := range []string{"[2] Projects", "[3] Sessions", "[4] Tasks"} {
		if strings.Contains(half, hidden) {
			t.Errorf("half mode: %q should not be visible, got:\n%s", hidden, half)
		}
	}

	press(app, d, '+')
	if d.mode != ScreenFull {
		t.Fatalf("mode = %v, want full", d.mode)
	}
	full := text()
	if strings.Contains(full, "Detail") {
		t.Errorf("full mode: Detail should be hidden, got:\n%s", full)
	}
	if !strings.Contains(full, "[1] Attention") {
		t.Errorf("full mode: the focused panel should fill the screen, got:\n%s", full)
	}

	press(app, d, '+')
	if d.mode != ScreenNormal {
		t.Fatalf("mode = %v, want normal (wrapped)", d.mode)
	}

	press(app, d, '_')
	if d.mode != ScreenFull {
		t.Fatalf("_ from normal: mode = %v, want full (wraps backward)", d.mode)
	}
}

// TestStatusBarChangesWithFocus covers the deferred Task 13 wiring: the
// bottom row is rebuilt from whichever panel has focus, so switching focus
// must change what it shows (Attention alone declares "snooze").
func TestStatusBarChangesWithFocus(t *testing.T) {
	d, app, screen := newTestDashboard(t, 80, 50)
	statusRow := func() string { return screenLines(screen)[49] }

	onAttention := statusRow()
	if !strings.Contains(onAttention, "snooze") {
		t.Errorf("status bar with Attention focused = %q, want it to mention snooze", onAttention)
	}

	press(app, d, '2')
	onProjects := statusRow()
	if strings.Contains(onProjects, "snooze") {
		t.Errorf("status bar with Projects focused = %q, want snooze gone (Attention-only binding)", onProjects)
	}
	if onProjects == onAttention {
		t.Error("status bar did not change when focus moved from Attention to Projects")
	}
}

// TestStatusBarNowShowsTheChromeEscapeHatch guards a review finding:
// chromeKeys() ("/", "Ctrl+S", "?", "@") was declared with DisplayOnScreen
// set on three of them, but was never actually fed into footerText/
// StatusBar — so the escape hatch StatusBar's own doc comment describes
// protecting was never really on the bar. globalBarKeys (see its own doc
// comment in app.go) fixes that; this confirms the bar genuinely shows it
// now, and that @ (DisplayOnScreen: false) still does not.
func TestStatusBarNowShowsTheChromeEscapeHatch(t *testing.T) {
	d, _, _ := newTestDashboard(t, 80, 50)
	got := d.footerText(80)
	for _, want := range []string{"?:keybindings", "/:search", "Ctrl+S:filter"} {
		if !strings.Contains(got, want) {
			t.Errorf("status bar = %q, want it to contain %q", got, want)
		}
	}
	if strings.Contains(got, "@:log") {
		t.Errorf("status bar = %q, want @ (DisplayOnScreen: false) absent", got)
	}
}

// TestQuestionMarkSurvivesOnTheBarWhenLocalsAreDropped is the test the
// review asked for directly: at a width narrow enough that the focused
// panel's own local bindings have already been dropped, ? — declared last
// among globalBarKeys' own DisplayOnScreen entries — must still be the one
// thing left, exactly the guarantee StatusBar's own doc comment promises
// ("the final global binding... is the one field StatusBar guarantees at
// any width").
func TestQuestionMarkSurvivesOnTheBarWhenLocalsAreDropped(t *testing.T) {
	d, _, _ := newTestDashboard(t, 80, 50)

	wide := d.footerText(80)
	if !strings.Contains(wide, "snooze") {
		t.Fatal(`expected the Attention panel's own "snooze" local binding on a wide bar`)
	}

	narrow := d.footerText(3)
	if render.Width(narrow) != 3 {
		t.Fatalf("footerText(3) = %d columns, want exactly 3: %q", render.Width(narrow), narrow)
	}
	if strings.Contains(narrow, "snooze") {
		t.Errorf("local bindings should have been dropped at this width, got %q", narrow)
	}
	if !strings.Contains(narrow, "?") {
		t.Errorf("? must survive even once every local binding is dropped, got %q", narrow)
	}
}

// TestQAndCtrlCBothQuit drives the real Application.Run loop (not just
// handleKey's return value) so this proves the whole path: SetInputCapture
// consuming the event, Application.Stop actually tearing down the screen,
// and Run() returning — for both declared GlobalKeys spellings.
func TestQAndCtrlCBothQuit(t *testing.T) {
	cases := []struct {
		name string
		ev   *tcell.EventKey
	}{
		{"q", tcell.NewEventKey(tcell.KeyRune, 'q', tcell.ModNone)},
		{"Ctrl+C", tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModCtrl)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := newDashboard(attentionSnapshot())
			screen := tcell.NewSimulationScreen("UTF-8")
			app := tview.NewApplication()
			app.SetScreen(screen)
			screen.SetSize(80, 50)
			d.wire(app)

			done := make(chan error, 1)
			go func() { done <- app.Run() }()
			app.QueueEvent(c.ev)

			select {
			case err := <-done:
				if err != nil {
					t.Errorf("Run() returned an error: %v", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatalf("Run() did not return after %s — the application did not stop", c.name)
			}
		})
	}
}

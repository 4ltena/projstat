package tui

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// These tests drive d.handleMouse directly, the same way app_test.go's own
// keyboard tests drive d.handleKey directly rather than going through a real
// Application event loop (fireMouseActions' own down/up/click derivation is
// tview's concern, already verified by reading application.go for this
// task's own brief — handleMouse's signature already takes the derived
// action, so constructing that action directly is the right level to test
// at). Rects are read off the real screen after app.ForceDraw() — d.views
// entries are live *tview.TextView boxes laid out by the real Flex tree, so
// their GetRect()/GetInnerRect() reflect exactly what handleMouse's own
// hit-testing sees in production, without this file duplicating redraw's
// own offset arithmetic.

// TestMouseClickFocusesTheClickedPanel covers item 1: a click inside a
// non-focused side panel's rect focuses it through Layout.Focus, and the
// event is consumed (not left for tview's own native setFocus).
func TestMouseClickFocusesTheClickedPanel(t *testing.T) {
	d, app, _ := newTestDashboard(t, 80, 50)
	app.ForceDraw()

	if got := d.layout.Focused().Key(); got != d.attention.Key() {
		t.Fatalf("test setup: initial focus = %q, want %q", got, d.attention.Key())
	}

	rect := d.views[d.projects.Key()]
	x, y, _, _ := rect.GetRect()
	ev, _ := d.handleMouse(tcell.NewEventMouse(x+2, y+2, tcell.Button1, tcell.ModNone), tview.MouseLeftDown)

	if ev != nil {
		t.Error("handleMouse returned a non-nil event for a handled click, want it consumed (nil)")
	}
	if got := d.layout.Focused().Key(); got != d.projects.Key() {
		t.Errorf("Focused().Key() = %q after clicking Projects, want %q", got, d.projects.Key())
	}
}

// TestMouseClickOutsideAnyPanelDoesNothing covers item 2: a click on the
// status bar (outside every side panel's rect) changes no focus and does
// not panic.
func TestMouseClickOutsideAnyPanelDoesNothing(t *testing.T) {
	d, app, _ := newTestDashboard(t, 80, 50)
	app.ForceDraw()

	before := d.layout.Focused().Key()

	sx, sy, _, _ := d.statusView.GetRect()
	ev, _ := d.handleMouse(tcell.NewEventMouse(sx, sy, tcell.Button1, tcell.ModNone), tview.MouseLeftDown)

	if ev == nil {
		t.Error("handleMouse consumed a click outside every side panel, want it passed through unchanged")
	}
	if got := d.layout.Focused().Key(); got != before {
		t.Errorf("Focused().Key() = %q after an outside click, want unchanged %q", got, before)
	}
}

// TestMouseHoverMovesTheFocusedPanelsCursorAcrossAScroll covers item 3: a
// MouseMove over a row inside the currently focused (and scrolled, top > 0)
// panel moves that panel's cursor to the absolute row under the pointer —
// not just the unscrolled offset==index case.
func TestMouseHoverMovesTheFocusedPanelsCursorAcrossAScroll(t *testing.T) {
	const n, atRiskIdx = 15, 9
	d, app, _ := buildTestDashboard(t, manyProjectsSnapshot(n, atRiskIdx), 80, 50)

	press(app, d, '2')
	for i := 0; i < 13; i++ {
		press(app, d, 'j')
	}
	for i := 0; i < 4; i++ {
		press(app, d, 'k')
	}
	if d.projects.top == 0 {
		t.Fatal("test setup: Projects panel did not actually scroll (top is still 0)")
	}
	windowedCursor := d.projects.cursor - d.projects.top
	if windowedCursor <= 0 {
		t.Fatalf("test setup: windowedCursor = %d, want > 0 (cursor must not be the first visible row)", windowedCursor)
	}

	v := d.views[d.projects.Key()]
	ix, iy, _, _ := v.GetInnerRect()

	// Hover row offset 0 — the first visible row, top of the scrolled
	// window — which is a different absolute row than the current cursor
	// (guaranteed by windowedCursor > 0 above).
	ev, _ := d.handleMouse(tcell.NewEventMouse(ix, iy, tcell.ButtonNone, tcell.ModNone), tview.MouseMove)

	if ev != nil {
		t.Error("handleMouse returned a non-nil event for a handled hover, want it consumed (nil)")
	}
	if d.projects.cursor != d.projects.top {
		t.Errorf("Projects.cursor = %d after hovering the top visible row, want %d (= top)", d.projects.cursor, d.projects.top)
	}
}

// TestMouseHoverOnUnfocusedPanelDoesNothing covers item 4: hovering a side
// panel that does not currently have focus must not move its cursor — only
// the focused panel (Layout.Underlying()) responds to hover.
func TestMouseHoverOnUnfocusedPanelDoesNothing(t *testing.T) {
	d, app, _ := newTestDashboard(t, 80, 50)
	app.ForceDraw()

	if got := d.layout.Focused().Key(); got != d.attention.Key() {
		t.Fatalf("test setup: initial focus = %q, want %q", got, d.attention.Key())
	}
	before := d.projects.cursor

	v := d.views[d.projects.Key()]
	ix, iy, _, _ := v.GetInnerRect()
	// Row offset 1 inside Projects' own box — Projects is not focused
	// (Attention is), so this must be a no-op.
	ev, _ := d.handleMouse(tcell.NewEventMouse(ix, iy+1, tcell.ButtonNone, tcell.ModNone), tview.MouseMove)

	if ev == nil {
		t.Error("handleMouse consumed a hover over an unfocused panel, want it passed through unchanged")
	}
	if d.projects.cursor != before {
		t.Errorf("Projects.cursor = %d after hovering it while unfocused, want unchanged %d", d.projects.cursor, before)
	}
}

// TestMouseHoverPastLastRowDoesNothing covers item 5: hovering inside a
// focused panel's box, but below its last real row (into emptyLines'
// padding), must not panic and must not move the cursor — RowAtOffset's own
// bounds check doing its job, confirmed here at the handleMouse integration
// level rather than only Step 1's unit test.
func TestMouseHoverPastLastRowDoesNothing(t *testing.T) {
	d, app, _ := newTestDashboard(t, 80, 50) // attentionSnapshot(): 2 rows
	app.ForceDraw()

	if got := d.layout.Focused().Key(); got != d.attention.Key() {
		t.Fatalf("test setup: initial focus = %q, want %q", got, d.attention.Key())
	}
	if d.attention.count < 2 {
		t.Fatalf("test setup: Attention.count = %d, want at least 2 real rows", d.attention.count)
	}
	before := d.attention.cursor

	v := d.views[d.attention.Key()]
	ix, iy, _, ih := v.GetInnerRect()
	if ih <= d.attention.count {
		t.Fatalf("test setup: inner height %d leaves no blank padding below %d real rows", ih, d.attention.count)
	}

	// One row past the last real row: inside the box, but in emptyLines'
	// padding, not a real row.
	ev, _ := d.handleMouse(tcell.NewEventMouse(ix, iy+d.attention.count, tcell.ButtonNone, tcell.ModNone), tview.MouseMove)

	if ev == nil {
		t.Error("handleMouse consumed a hover past the last real row, want it passed through unchanged")
	}
	if d.attention.cursor != before {
		t.Errorf("Attention.cursor = %d after hovering past the last real row, want unchanged %d", d.attention.cursor, before)
	}
}

// TestMouseClickOnMainPanelFocusesMain covers fix-round-1 finding 1: a
// click on d.mainView's own rect (the reflecting detail panel on the
// right) focuses Main through Layout.FocusMain, the same target the "0"
// key already reaches (see TestZeroKeyFocusesMain, which this test
// mirrors) — d.sideAt only ever covers the four side panels, so Main needs
// its own hit test in handleMouse.
func TestMouseClickOnMainPanelFocusesMain(t *testing.T) {
	d, app, _ := newTestDashboard(t, 80, 50)
	app.ForceDraw()

	if got := d.layout.Focused().Key(); got != d.attention.Key() {
		t.Fatalf("test setup: initial focus = %q, want %q", got, d.attention.Key())
	}

	x, y, _, _ := d.mainView.GetRect()
	ev, _ := d.handleMouse(tcell.NewEventMouse(x+2, y+2, tcell.Button1, tcell.ModNone), tview.MouseLeftDown)

	if ev != nil {
		t.Error("handleMouse returned a non-nil event for a handled Main click, want it consumed (nil)")
	}
	if got := d.layout.Focused().Key(); got != d.main.Key() {
		t.Errorf("Focused().Key() = %q after clicking Main, want %q", got, d.main.Key())
	}
}

// TestMouseClickWhileModalOpenDoesNotReassignFocus covers fix-round-1
// finding 2's click half: pageBoard (and every side panel's TextView on
// it) stays visible — just visually covered — under help/palette/confirm/
// the search prompt, so a click landing on a still-valid side-panel rect
// while a modal has focus must not touch Layout.focused at all. Left
// unguarded, the click would silently pick a different "underlying" panel
// than the one the user actually had selected before the modal opened —
// surfacing only once the modal closes and ClearModal restores it.
func TestMouseClickWhileModalOpenDoesNotReassignFocus(t *testing.T) {
	d, app, _ := newTestDashboard(t, 80, 50)
	press(app, d, '2') // focus Projects
	press(app, d, '/') // open the search prompt: a modal on top of Projects

	if d.layout.Modal() == nil {
		t.Fatal("test setup: \"/\" did not open a modal")
	}
	if got := d.layout.Underlying().Key(); got != d.projects.Key() {
		t.Fatalf("test setup: Underlying().Key() = %q, want %q (Projects, under the modal)", got, d.projects.Key())
	}
	focusedBefore := d.layout.Focused().Key()

	// Click on Attention's own still-valid (but visually covered) rect —
	// a different panel than the one currently underlying the modal, so a
	// bug here is observable as Underlying() changing to "attention".
	rect := d.views[d.attention.Key()]
	x, y, _, _ := rect.GetRect()
	ev, _ := d.handleMouse(tcell.NewEventMouse(x+2, y+2, tcell.Button1, tcell.ModNone), tview.MouseLeftDown)

	if ev != nil {
		t.Error("handleMouse returned a non-nil event for a click while a modal is open, want it swallowed but the event itself still consumed (nil) — see doc comment")
	}
	if got := d.layout.Focused().Key(); got != focusedBefore {
		t.Errorf("Focused().Key() = %q after a click while a modal is open, want unchanged %q", got, focusedBefore)
	}
	if got := d.layout.Underlying().Key(); got != d.projects.Key() {
		t.Errorf("Underlying().Key() = %q after a click while a modal is open, want unchanged %q (Projects) — not the panel that was clicked", got, d.projects.Key())
	}
}

// TestMouseHoverWhileModalOpenDoesNotMoveCursor covers fix-round-1 finding
// 2's hover half: ordinary mouse movement over the focused panel's own
// (visually covered) row while a modal is open must not move that panel's
// cursor — otherwise reading whatever the modal shows would silently drag
// the invisible board's selection around underneath it.
func TestMouseHoverWhileModalOpenDoesNotMoveCursor(t *testing.T) {
	d, app, _ := newTestDashboard(t, 80, 50)
	press(app, d, '2') // focus Projects
	before := d.projects.cursor

	press(app, d, '/') // open the search prompt: a modal on top of Projects
	if d.layout.Modal() == nil {
		t.Fatal("test setup: \"/\" did not open a modal")
	}

	v := d.views[d.projects.Key()]
	ix, iy, _, _ := v.GetInnerRect()
	// Row offset 1 — a different row than the cursor's current one (0),
	// so a bug here is observable as the cursor actually moving.
	ev, _ := d.handleMouse(tcell.NewEventMouse(ix, iy+1, tcell.ButtonNone, tcell.ModNone), tview.MouseMove)

	if ev != nil {
		t.Error("handleMouse returned a non-nil event for a hover while a modal is open, want it swallowed (nil) — see doc comment")
	}
	if d.projects.cursor != before {
		t.Errorf("Projects.cursor = %d after hovering while a modal is open, want unchanged %d", d.projects.cursor, before)
	}
}

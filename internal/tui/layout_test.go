package tui

import "testing"

// stub and stubContext are declared once, in screenmode_test.go — this file
// reuses them rather than declaring a second copy (see that file's doc
// comment on stubContext for why only one may exist).

func TestSideWidthGivesTheMainPanelTheMajority(t *testing.T) {
	l := NewLayout(nil, nil)
	for _, total := range []int{80, 100, 120, 200} {
		side := l.SideWidth(total)
		if side >= total-side {
			t.Errorf("total=%d side=%d main=%d, want the main panel wider", total, side, total-side)
		}
	}
}

func TestSideWidthNeverCollapses(t *testing.T) {
	l := NewLayout(nil, nil)
	if got := l.SideWidth(40); got < MinSideWidth {
		t.Errorf("SideWidth(40) = %d, want at least %d", got, MinSideWidth)
	}
}

func TestSideWidthIsCapped(t *testing.T) {
	l := NewLayout(nil, nil)
	if got := l.SideWidth(400); got > MaxSideWidth {
		t.Errorf("SideWidth(400) = %d, want at most %d", got, MaxSideWidth)
	}
}

func TestFocusIndexIsOneBased(t *testing.T) {
	l := NewLayout([]Context{stub("a"), stub("b")}, stub("main"))
	if !l.FocusIndex(1) || l.Focused().Key() != "a" {
		t.Errorf("FocusIndex(1) should select the first side panel, got %q", l.Focused().Key())
	}
	if l.FocusIndex(3) {
		t.Error("FocusIndex(3) with two panels should report false")
	}
}

func TestNextWrapsAround(t *testing.T) {
	l := NewLayout([]Context{stub("a"), stub("b")}, stub("main"))
	l.FocusIndex(2)
	l.Next()
	if l.Focused().Key() != "a" {
		t.Errorf("Next from the last panel should wrap, got %q", l.Focused().Key())
	}
}

// TestFocusedIndexTracksFocus guards the raw index VisibleSides needs:
// -1 while the main panel has focus, otherwise the same index FocusIndex set.
func TestFocusedIndexTracksFocus(t *testing.T) {
	l := NewLayout([]Context{stub("a"), stub("b")}, stub("main"))
	if got := l.FocusedIndex(); got != 0 {
		t.Errorf("initial FocusedIndex() = %d, want 0", got)
	}
	l.FocusIndex(2)
	if got := l.FocusedIndex(); got != 1 {
		t.Errorf("FocusedIndex() = %d, want 1 after FocusIndex(2)", got)
	}
	l.FocusMain()
	if got := l.FocusedIndex(); got != -1 {
		t.Errorf("FocusedIndex() = %d, want -1 once the main panel has focus", got)
	}
}

// TestSetModalTakesFocusAheadOfSidesAndMain covers Task 15's addition:
// a modal context (the search/filter prompt) must be what Focused()
// returns the moment it is set, regardless of which side panel currently
// holds l.focused, since it is what lets that prompt's own Bindings()
// shadow a normally-global key in handleKey's routing.
func TestSetModalTakesFocusAheadOfSidesAndMain(t *testing.T) {
	l := NewLayout([]Context{stub("a"), stub("b")}, stub("main"))
	l.FocusIndex(2) // focus "b"

	modal := stub("modal")
	l.SetModal(modal)
	if got := l.Focused().Key(); got != "modal" {
		t.Errorf("Focused() with a modal set = %q, want %q", got, "modal")
	}
	if got := l.Modal().Key(); got != "modal" {
		t.Errorf("Modal() = %q, want %q", got, "modal")
	}
}

// TestClearModalRestoresWhicheverPanelHadFocus covers the other half:
// ClearModal must not disturb l.focused, so focus reverts to the exact
// panel a search/filter prompt was opened on top of, not to the first
// panel or the main panel.
func TestClearModalRestoresWhicheverPanelHadFocus(t *testing.T) {
	l := NewLayout([]Context{stub("a"), stub("b")}, stub("main"))
	l.FocusIndex(2) // focus "b"
	l.SetModal(stub("modal"))
	l.ClearModal()

	if got := l.Focused().Key(); got != "b" {
		t.Errorf("Focused() after ClearModal = %q, want %q (the panel focused before the modal)", got, "b")
	}
	if l.Modal() != nil {
		t.Errorf("Modal() after ClearModal = %v, want nil", l.Modal())
	}
}

// TestUnderlyingIgnoresAnActiveModal covers what Underlying is for:
// resolveMain, syncTasksProject, and paintBorders in app.go all need "the
// side/main panel a modal is currently open on top of", not the modal
// itself — Underlying must return that even while SetModal is active,
// which is exactly where Focused() intentionally differs.
func TestUnderlyingIgnoresAnActiveModal(t *testing.T) {
	l := NewLayout([]Context{stub("a"), stub("b")}, stub("main"))
	l.FocusIndex(2) // focus "b"

	if got := l.Underlying().Key(); got != "b" {
		t.Fatalf("Underlying() with no modal = %q, want %q", got, "b")
	}

	l.SetModal(stub("modal"))
	if got := l.Underlying().Key(); got != "b" {
		t.Errorf("Underlying() with a modal active = %q, want %q (unaffected by the modal)", got, "b")
	}
	if got := l.Focused().Key(); got != "modal" {
		t.Errorf("Focused() with a modal active = %q, want %q (Underlying and Focused must differ here)", got, "modal")
	}
}

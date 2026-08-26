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

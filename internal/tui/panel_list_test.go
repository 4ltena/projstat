package tui

import "testing"

// TestListRowAtOffset covers RowAtOffset (panel_list.go) directly against a
// bare *list value — no panel type needed, since every side panel gets this
// for free by embedding list. Three cases: a scrolled window (top > 0, so a
// wrong l.top+offset would be the easiest bug here), past the last visible
// row (blank padding), and a negative offset.
func TestListRowAtOffset(t *testing.T) {
	l := &list{top: 5, count: 12}

	if idx, ok := l.RowAtOffset(0); !ok || idx != 5 {
		t.Errorf("RowAtOffset(0) = (%d, %v), want (5, true)", idx, ok)
	}
	if idx, ok := l.RowAtOffset(3); !ok || idx != 8 {
		t.Errorf("RowAtOffset(3) = (%d, %v), want (8, true)", idx, ok)
	}

	// top+offset == count-1 is still the last real row; count and beyond is
	// blank padding (emptyLines) with nothing for the cursor to land on.
	if idx, ok := l.RowAtOffset(6); !ok || idx != 11 {
		t.Errorf("RowAtOffset(6) = (%d, %v), want (11, true) — the last real row", idx, ok)
	}
	if _, ok := l.RowAtOffset(7); ok {
		t.Error("RowAtOffset(7) = ok, want false — one past the last real row, into blank padding")
	}
	if _, ok := l.RowAtOffset(100); ok {
		t.Error("RowAtOffset(100) = ok, want false — well past the visible row count")
	}

	if _, ok := l.RowAtOffset(-1); ok {
		t.Error("RowAtOffset(-1) = ok, want false — a negative offset")
	}
}

package tui

import (
	"testing"

	"github.com/4ltena/projstat/internal/tui/state"
)

// stubContext is a minimal Context used only by this package's tests. Task
// 12 defines its own stubContext for wiring app.go; at the time this file
// was written no such type existed anywhere in internal/tui, so this one is
// it. If Task 12 lands a second one, the two need to be reconciled (reuse
// this one, or rename) rather than left as a duplicate.
type stubContext struct {
	key string
}

func stub(key string) *stubContext { return &stubContext{key: key} }

func (s *stubContext) Key() string                                { return s.key }
func (s *stubContext) Title() string                              { return s.key }
func (s *stubContext) Kind() Kind                                 { return KindSide }
func (s *stubContext) Bindings() BindingSet                       { return nil }
func (s *stubContext) Render(_ state.Snapshot, _, _ int) []string { return nil }
func (s *stubContext) Selected() string                           { return "" }

func TestScreenModeCycles(t *testing.T) {
	m := ScreenNormal
	m = m.Next()
	if m != ScreenHalf {
		t.Fatalf("got %v, want half", m)
	}
	m = m.Next()
	if m != ScreenFull {
		t.Fatalf("got %v, want full", m)
	}
	if m.Next() != ScreenNormal {
		t.Errorf("full should wrap to normal, got %v", m.Next())
	}
	if ScreenNormal.Prev() != ScreenFull {
		t.Errorf("normal should wrap back to full, got %v", ScreenNormal.Prev())
	}
}

func TestNormalShowsEveryPanel(t *testing.T) {
	sides := []Context{stub("a"), stub("b"), stub("c")}
	if got := VisibleSides(ScreenNormal, sides, 1); len(got) != 3 {
		t.Errorf("got %d panels, want 3", len(got))
	}
	if !ShowMain(ScreenNormal) {
		t.Error("normal shows the main panel")
	}
}

func TestHalfShowsOnlyTheFocusedSideAndMain(t *testing.T) {
	sides := []Context{stub("a"), stub("b"), stub("c")}
	got := VisibleSides(ScreenHalf, sides, 1)
	if len(got) != 1 || got[0].Key() != "b" {
		t.Errorf("got %v, want only the focused panel", keys(got))
	}
	if !ShowMain(ScreenHalf) {
		t.Error("half keeps the main panel")
	}
}

func TestFullShowsOnlyTheFocusedPanel(t *testing.T) {
	sides := []Context{stub("a"), stub("b"), stub("c")}
	got := VisibleSides(ScreenFull, sides, 2)
	if len(got) != 1 || got[0].Key() != "c" {
		t.Errorf("got %v, want only the focused panel", keys(got))
	}
	if ShowMain(ScreenFull) {
		t.Error("full hides the main panel")
	}
}

func keys(cs []Context) []string {
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.Key())
	}
	return out
}

// TestScreenModeCyclingReturnsToStartAfterThreeSteps covers every starting
// mode in both directions: three Next()s or three Prev()s is a full lap of a
// 3-value cycle, so it must land back where it started.
func TestScreenModeCyclingReturnsToStartAfterThreeSteps(t *testing.T) {
	for _, start := range []ScreenMode{ScreenNormal, ScreenHalf, ScreenFull} {
		fwd := start
		for i := 0; i < 3; i++ {
			fwd = fwd.Next()
		}
		if fwd != start {
			t.Errorf("Next() x3 from %v = %v, want back to start", start, fwd)
		}

		back := start
		for i := 0; i < 3; i++ {
			back = back.Prev()
		}
		if back != start {
			t.Errorf("Prev() x3 from %v = %v, want back to start", start, back)
		}
	}
}

// TestVisibleSidesWithFocusedIndexOutOfRange covers a layout mid-rebuild,
// where the focused index can momentarily point past the (possibly shrunk)
// side list.
func TestVisibleSidesWithFocusedIndexOutOfRange(t *testing.T) {
	sides := []Context{stub("a"), stub("b")}
	if got := VisibleSides(ScreenHalf, sides, 5); got != nil {
		t.Errorf("focused index past the end should yield no visible side, got %v", keys(got))
	}
	if got := VisibleSides(ScreenFull, sides, -1); got != nil {
		t.Errorf("negative focused index should yield no visible side, got %v", keys(got))
	}
}

// TestVisibleSidesWithEmptySideList covers the other half of a layout
// mid-rebuild: the panel list itself is empty.
func TestVisibleSidesWithEmptySideList(t *testing.T) {
	var sides []Context
	if got := VisibleSides(ScreenNormal, sides, 0); len(got) != 0 {
		t.Errorf("empty side list under normal mode should stay empty, got %v", keys(got))
	}
	if got := VisibleSides(ScreenHalf, sides, 0); got != nil {
		t.Errorf("empty side list under half mode should yield nothing regardless of focus, got %v", keys(got))
	}
}

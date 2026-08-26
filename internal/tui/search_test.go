package tui

import (
	"testing"

	"github.com/4ltena/projstat/internal/tui/state"
)

func TestSearchFindsEveryMatchWithoutRemovingRows(t *testing.T) {
	rows := []string{"tools/projstat", "products/nodia", "tools/AIRouter", "web/portfolio"}
	s := NewSearch("tools", rows)
	if len(s.Matches) != 2 {
		t.Fatalf("Matches = %v, want 2", s.Matches)
	}
	if s.Matches[0] != 0 || s.Matches[1] != 2 {
		t.Errorf("Matches = %v, want indexes into the unfiltered rows", s.Matches)
	}
}

func TestSearchIsCaseInsensitive(t *testing.T) {
	rows := []string{"tools/AIRouter"}
	if s := NewSearch("airouter", rows); len(s.Matches) != 1 {
		t.Errorf("Matches = %v, want 1", s.Matches)
	}
}

func TestSearchCyclesAndWraps(t *testing.T) {
	rows := []string{"a-tools", "b", "c-tools"}
	s := NewSearch("tools", rows)
	if s.Current != 0 {
		t.Fatalf("Current = %d, want 0", s.Current)
	}
	s = s.Next()
	if s.Current != 1 {
		t.Fatalf("Current = %d, want 1", s.Current)
	}
	s = s.Next()
	if s.Current != 0 {
		t.Errorf("Next past the end should wrap, got %d", s.Current)
	}
	s = s.Prev()
	if s.Current != 1 {
		t.Errorf("Prev past the start should wrap, got %d", s.Current)
	}
}

func TestSearchStatusReportsThePosition(t *testing.T) {
	rows := []string{"a-tools", "b", "c-tools"}
	got := NewSearch("tools", rows).Status()
	want := `matches for "tools" (1 of 2)`
	if got != want {
		t.Errorf("Status() = %q, want %q", got, want)
	}
}

func TestSearchWithNoMatchesSaysSo(t *testing.T) {
	got := NewSearch("zzz", []string{"a"}).Status()
	if got != `no matches for "zzz"` {
		t.Errorf("Status() = %q", got)
	}
}

func TestFilterRemovesRows(t *testing.T) {
	rows := []state.Row{{Path: "tools/projstat"}, {Path: "products/nodia"}}
	got := Filter(rows, "tools")
	if len(got) != 1 || got[0].Path != "tools/projstat" {
		t.Errorf("Filter = %+v, want only the matching row", got)
	}
}

func TestFilterOnAnEmptyTermKeepsEverything(t *testing.T) {
	rows := []state.Row{{Path: "a"}, {Path: "b"}}
	if got := Filter(rows, ""); len(got) != 2 {
		t.Errorf("got %d rows, want 2", len(got))
	}
}

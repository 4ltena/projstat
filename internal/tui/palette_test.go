package tui

import "testing"

func TestPaletteEntriesFlattenEveryScope(t *testing.T) {
	got := PaletteEntries(
		BindingSet{{Keys: []string{"o"}, Description: "open in cmux"}},
		BindingSet{{Keys: []string{"q"}, Description: "quit"}},
	)
	if len(got) != 2 {
		t.Fatalf("got %d entries, want 2", len(got))
	}
	if got[0].Label != "open in cmux" {
		t.Errorf("Label = %q", got[0].Label)
	}
}

func TestPaletteEntriesIncludeUnboundActions(t *testing.T) {
	got := PaletteEntries(BindingSet{
		{Description: "regenerate PROGRESS.md"}, // no key at all
	})
	if len(got) != 1 || len(got[0].Keys) != 0 {
		t.Errorf("got %+v, want the unbound action listed", got)
	}
}

func TestFilterPaletteMatchesOnSubstring(t *testing.T) {
	entries := []PaletteEntry{
		{Label: "open in cmux"},
		{Label: "new workspace"},
		{Label: "regenerate PROGRESS.md"},
	}
	got := FilterPalette(entries, "work")
	if len(got) != 1 || got[0].Label != "new workspace" {
		t.Errorf("got %+v, want only new workspace", got)
	}
}

func TestFilterPaletteIsCaseInsensitive(t *testing.T) {
	entries := []PaletteEntry{{Label: "regenerate PROGRESS.md"}}
	if got := FilterPalette(entries, "progress"); len(got) != 1 {
		t.Errorf("got %d, want 1", len(got))
	}
}

func TestFilterPaletteOnAnEmptyQueryKeepsEverything(t *testing.T) {
	entries := []PaletteEntry{{Label: "a"}, {Label: "b"}}
	if got := FilterPalette(entries, ""); len(got) != 2 {
		t.Errorf("got %d, want 2", len(got))
	}
}

package tui

import "testing"

func TestHelpSectionsAreLocalGlobalNavigation(t *testing.T) {
	got := HelpSections(
		BindingSet{{Keys: []string{"s"}, Description: "snooze"}},
		BindingSet{{Keys: []string{"q"}, Description: "quit"}},
		BindingSet{{Keys: []string{"j"}, Description: "down"}},
	)
	want := []string{"Local", "Global", "Navigation"}
	if len(got) != 3 {
		t.Fatalf("got %d sections, want 3", len(got))
	}
	for i, w := range want {
		if got[i].Title != w {
			t.Errorf("section %d = %q, want %q", i, got[i].Title, w)
		}
	}
}

func TestHelpIncludesBindingsHiddenFromTheBar(t *testing.T) {
	local := BindingSet{
		{Keys: []string{"z"}, Description: "undo"}, // DisplayOnScreen is false
	}
	got := HelpSections(local, nil, nil)
	if len(got[0].Bindings) != 1 {
		t.Error("? must list bindings the bottom bar hides")
	}
}

func TestHelpSkipsEmptySections(t *testing.T) {
	got := HelpSections(BindingSet{{Keys: []string{"s"}, Description: "snooze"}}, nil, nil)
	if len(got) != 1 || got[0].Title != "Local" {
		t.Errorf("got %+v, want only the Local section", got)
	}
}

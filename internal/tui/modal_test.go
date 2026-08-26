package tui

import "testing"

func TestNeedsConfirmation(t *testing.T) {
	cases := map[string]bool{
		"new workspace":     true,  // creates a workspace and two processes
		"resume session":    true,  // starts an agent
		"regenerate report": true,  // rewrites a file outside this repo
		"open in cmux":      false, // only moves focus
		"snooze":            false, // reversible with z
		"priority":          false,
	}
	for action, want := range cases {
		if got := NeedsConfirmation(action); got != want {
			t.Errorf("NeedsConfirmation(%q) = %v, want %v", action, got, want)
		}
	}
}

func TestNeedsConfirmationDefaultsToTrueForUnknownActions(t *testing.T) {
	if !NeedsConfirmation("something new") {
		t.Error("an unlisted action must default to asking")
	}
}

package tui

import (
	"strings"
	"testing"

	"github.com/4ltena/projstat/internal/tui/render"
)

func TestLogKeepsOnlyTheMostRecentEntries(t *testing.T) {
	l := NewLog(3)
	// kind is "evt", not "scan": "scan" itself contains the letter "a", which
	// would make the "oldest entry dropped" assertion below pass trivially
	// (every surviving line still contains an "a", from "scan", regardless
	// of whether entry "a" itself survived) — a collision between the
	// brief's example kind and its own single-letter test data.
	for _, s := range []string{"a", "b", "c", "d"} {
		l.Add("evt", s)
	}
	lines := l.Lines(40)
	if len(lines) != 3 {
		t.Fatalf("got %d lines, want the capacity of 3", len(lines))
	}
	if !strings.Contains(lines[len(lines)-1], "d") {
		t.Errorf("the newest entry should be last, got %q", lines)
	}
	if strings.Contains(strings.Join(lines, " "), "a") {
		t.Error("the oldest entry should have been dropped")
	}
}

func TestLogLinesAreExactlyTheGivenWidth(t *testing.T) {
	l := NewLog(2)
	l.Add("cmux", "select-workspace school/internships/jigjig/sabera-presentation-copilot")
	for _, line := range l.Lines(30) {
		if render.Width(line) != 30 {
			t.Errorf("width = %d, want 30: %q", render.Width(line), line)
		}
	}
}

func TestLogCarriesTheKind(t *testing.T) {
	l := NewLog(1)
	l.Add("cmux", "open")
	if !strings.Contains(l.Lines(40)[0], "cmux") {
		t.Errorf("the kind should be visible, got %q", l.Lines(40)[0])
	}
}

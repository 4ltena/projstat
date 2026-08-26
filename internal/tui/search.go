package tui

import (
	"fmt"
	"strings"

	"github.com/4ltena/projstat/internal/tui/state"
)

// Search highlights and jumps without removing rows.
//
// Search and Filter are deliberately separate keys. A search that silently
// removes rows makes the "X of N" counter lie about how many projects exist,
// which is the number the board is for.
type Search struct {
	Term    string
	Matches []int // indexes into the unfiltered rows
	Current int   // index into Matches
}

// NewSearch matches term against the rendered text of each row.
func NewSearch(term string, rows []string) Search {
	s := Search{Term: term}
	if term == "" {
		return s
	}
	needle := strings.ToLower(term)
	for i, r := range rows {
		if strings.Contains(strings.ToLower(r), needle) {
			s.Matches = append(s.Matches, i)
		}
	}
	return s
}

func (s Search) Next() Search {
	if len(s.Matches) == 0 {
		return s
	}
	s.Current = (s.Current + 1) % len(s.Matches)
	return s
}

func (s Search) Prev() Search {
	if len(s.Matches) == 0 {
		return s
	}
	s.Current = (s.Current - 1 + len(s.Matches)) % len(s.Matches)
	return s
}

// Row is the row index the cursor should sit on, or -1 when nothing matched.
func (s Search) Row() int {
	if len(s.Matches) == 0 {
		return -1
	}
	return s.Matches[s.Current]
}

// Status is the footer line while a search is active.
func (s Search) Status() string {
	if len(s.Matches) == 0 {
		return fmt.Sprintf("no matches for %q", s.Term)
	}
	return fmt.Sprintf("matches for %q (%d of %d)", s.Term, s.Current+1, len(s.Matches))
}

// Filter removes rows, which is the other thing entirely.
func Filter(rows []state.Row, term string) []state.Row {
	if term == "" {
		return rows
	}
	needle := strings.ToLower(term)
	out := make([]state.Row, 0, len(rows))
	for _, r := range rows {
		if strings.Contains(strings.ToLower(r.Path), needle) ||
			strings.Contains(strings.ToLower(r.Category), needle) {
			out = append(out, r)
		}
	}
	return out
}

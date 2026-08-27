package tui

import (
	"github.com/4ltena/projstat/internal/tui/render"
	"github.com/4ltena/projstat/internal/tui/state"
)

// Projects is the day-to-day project list: everything not parked, finished,
// or unknown.
//
// showAll swaps in every row regardless of that filter. Nothing in this task
// wires a key to flip it yet — it exists so the row-selection logic
// (s.Active() vs s.Rows) is in one place for whichever later task adds the
// "show all projects" toggle, rather than that task having to touch this
// panel's Render at all.
//
// filter is Ctrl+S's target (see search.go and app.go's startFilter): unlike
// search, it actually removes rows, so the count in Title() shrinks with it
// — that shrinking, unlike search leaving it untouched, is the whole point.
type Projects struct {
	list
	rows    []state.Row
	showAll bool
	filter  string
}

func NewProjects() *Projects {
	p := &Projects{}
	p.number, p.name = 2, "Projects"
	return p
}

func (p *Projects) Key() string { return "projects" }

func (p *Projects) Render(s state.Snapshot, w, h int) []string {
	p.rows = p.rowsFor(s)
	p.clamp(len(p.rows), h)
	if len(p.rows) == 0 {
		return emptyLines("no projects", w, h)
	}
	rows := p.window(p.rows, h)
	lines := render.ProjectList(rows, w)
	return colorizeRows(lines, p.cursor-p.top, func(i int) string {
		return healthColor(rows[i].Health.Level)
	})
}

// rowsFor is what Render filters and windows, exposed on its own so
// dashboard.reselectAfterEdit (app.go) can ask "where would this project
// land right now" without a full Render pass — see rowLister's own doc
// comment: s.Active()'s own sort (like s.Attention()'s) ranks pinned above
// priority above recency, so the row under the cursor can move the moment
// an edit changes either.
func (p *Projects) rowsFor(s state.Snapshot) []state.Row {
	var base []state.Row
	if p.showAll {
		base = s.Rows
	} else {
		base = s.Active()
	}
	return Filter(base, p.filter)
}

// rowKeys is cursorPanel's own row-identity accessor (app.go's
// capturePositions/restorePositions) — the same rowsFor, mapped down to just
// the Path each row is identified by.
func (p *Projects) rowKeys(s state.Snapshot) []string {
	rows := p.rowsFor(s)
	keys := make([]string, len(rows))
	for i, r := range rows {
		keys[i] = r.Path
	}
	return keys
}

func (p *Projects) Selected() string {
	if p.cursor < 0 || p.cursor >= len(p.rows) {
		return ""
	}
	return p.rows[p.cursor].Path
}

func (p *Projects) Bindings() BindingSet {
	bs := p.searchBindings(BindingSet{
		{Keys: []string{"j", "Down"}, Description: "down"},
		{Keys: []string{"k", "Up"}, Description: "up"},
	})
	// searchBindings already declared "Esc" (clear an in-progress/confirmed
	// search); BindingSet.Validate rejects the same key declared twice, so
	// giving Esc its second duty here — clearing a confirmed filter — has
	// to rewrite that entry's Handler rather than append a second one. The
	// two cases are mutually exclusive by construction: while the Ctrl+S
	// prompt is composing, it holds modal focus and claims Esc itself (see
	// prompt.go), so escHandler only ever runs once that prompt has closed,
	// with p.searching meaning "an in-progress/confirmed Projects search"
	// and p.filter meaning "a confirmed Ctrl+S filter" — never both at once
	// contending for the same press, since escHandler always prefers a live
	// search when both happen to be true (see its own doc comment).
	//
	// Description is rewritten alongside Handler: the shared entry
	// (panel_list.go's searchBindings) only ever says "clear search", which
	// would leave the ? screen — the one place a user would look for what
	// this now does — telling them Esc does less than it actually does on
	// this one panel. Only this copy changes; the other three panels still
	// get the shared, single-duty description.
	for i, b := range bs {
		if len(b.Keys) == 1 && b.Keys[0] == "Esc" {
			bs[i].Handler = p.escHandler
			bs[i].Description = "clear search/filter"
		}
	}
	return bs
}

// escHandler gives Esc dual duty on Projects, the only panel with a filter:
// clear an in-progress or confirmed search first (list.searchClear, shared
// with every other panel), and only when no search is running, clear a
// confirmed filter instead.
//
// This exists because confirming Ctrl+S with an empty buffer already clears
// a filter, but nothing about that is discoverable — a user reaches for Esc,
// the key that cancels everything else in this board, and before this it
// did nothing once a filter was confirmed (searchClear is a no-op when
// !l.searching). Esc during a search still leaves any filter untouched: only
// the search itself is what Esc claims when one is active.
func (p *Projects) escHandler() error {
	if p.searching {
		return p.searchClear()
	}
	if p.filter != "" {
		p.filter = ""
	}
	return nil
}

// SearchRows is the text "/" matches against for this panel — see
// Attention.SearchRows. Deliberately built from p.rows (the already-Filter'd
// set), not the unfiltered snapshot: search operating on top of an active
// filter should only ever jump within what is still visible.
func (p *Projects) SearchRows() []string {
	out := make([]string, len(p.rows))
	for i, r := range p.rows {
		out[i] = r.Path
	}
	return out
}

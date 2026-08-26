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
type Projects struct {
	list
	rows    []state.Row
	showAll bool
}

func NewProjects() *Projects {
	p := &Projects{}
	p.number, p.name = 2, "Projects"
	return p
}

func (p *Projects) Key() string { return "projects" }

func (p *Projects) Render(s state.Snapshot, w, h int) []string {
	if p.showAll {
		p.rows = s.Rows
	} else {
		p.rows = s.Active()
	}
	p.clamp(len(p.rows), h)
	if len(p.rows) == 0 {
		return emptyLines("no projects", w, h)
	}
	return render.ProjectList(p.window(p.rows, h), w)
}

func (p *Projects) Selected() string {
	if p.cursor < 0 || p.cursor >= len(p.rows) {
		return ""
	}
	return p.rows[p.cursor].Path
}

func (p *Projects) Bindings() BindingSet {
	return BindingSet{
		{Keys: []string{"j", "Down"}, Description: "down"},
		{Keys: []string{"k", "Up"}, Description: "up"},
	}
}

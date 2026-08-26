package tui

import (
	"github.com/4ltena/projstat/internal/tui/render"
	"github.com/4ltena/projstat/internal/tui/state"
)

// Attention is the panel the board opens on: what is going wrong, and what is
// not being tracked.
type Attention struct {
	list
	rows []state.Row
}

func NewAttention() *Attention {
	a := &Attention{}
	a.number, a.name = 1, "Attention"
	return a
}

func (a *Attention) Key() string { return "attention" }

func (a *Attention) Render(s state.Snapshot, w, h int) []string {
	a.rows = s.Attention()
	a.clamp(len(a.rows), h)
	if len(a.rows) == 0 {
		return emptyLines("nothing needs attention", w, h)
	}
	return render.ProjectList(a.window(a.rows, h), w)
}

func (a *Attention) Selected() string {
	if a.cursor < 0 || a.cursor >= len(a.rows) {
		return ""
	}
	return a.rows[a.cursor].Path
}

func (a *Attention) Bindings() BindingSet {
	return a.searchBindings(BindingSet{
		{Keys: []string{"j", "Down"}, Description: "down"},
		{Keys: []string{"k", "Up"}, Description: "up"},
		{Keys: []string{"s"}, Description: "snooze", DisplayOnScreen: true},
	})
}

// SearchRows is the text "/" matches against for this panel — the same
// Path Filter matches against, and the same order a.rows is in, so a
// match's index lands the cursor on the right row.
func (a *Attention) SearchRows() []string {
	out := make([]string, len(a.rows))
	for i, r := range a.rows {
		out[i] = r.Path
	}
	return out
}

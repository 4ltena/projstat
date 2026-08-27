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

	// onSnooze is wired by dashboard's own construction (see app.go's
	// newDashboard) to the handler that actually asks for a snooze
	// duration and applies it. Attention itself has no access to the
	// annotation store, the undo stack, or the command log that handler
	// needs, so it is handed in as a closure rather than built here — the
	// same shape newHelpScreen already takes two dashboard methods as
	// constructor args for the same reason.
	//
	// nil-safe: Bindings()' own Handler no-ops when it is unset, which is
	// exactly the state every test that constructs Attention directly
	// (NewAttention(), not through newDashboard) leaves it in.
	onSnooze func()
}

func NewAttention() *Attention {
	a := &Attention{}
	a.number, a.name = 1, "Attention"
	return a
}

func (a *Attention) Key() string { return "attention" }

func (a *Attention) Render(s state.Snapshot, w, h int) []string {
	a.rows = a.rowsFor(s)
	a.clamp(len(a.rows), h)
	if len(a.rows) == 0 {
		return emptyLines("nothing needs attention", w, h)
	}
	rows := a.window(a.rows, h)
	lines := render.ProjectList(rows, w)
	return colorizeRows(lines, a.cursor-a.top, func(i int) string {
		return healthColor(rows[i].Health.Level)
	})
}

// rowsFor is what Render sorts and windows, exposed on its own so
// dashboard.reselectAfterEdit (app.go) can ask "where would this project
// land right now" without a full Render pass — see rowLister's own doc
// comment on why that matters: s.Attention() re-sorts by priority and pin
// on every annotation edit, so the row under the cursor can move.
func (a *Attention) rowsFor(s state.Snapshot) []state.Row { return s.Attention() }

// rowKeys is cursorPanel's own row-identity accessor (app.go's
// capturePositions/restorePositions) — the same rowsFor, mapped down to just
// the Path each row is identified by.
func (a *Attention) rowKeys(s state.Snapshot) []string {
	rows := a.rowsFor(s)
	keys := make([]string, len(rows))
	for i, r := range rows {
		keys[i] = r.Path
	}
	return keys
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
		{Keys: []string{"s"}, Description: "snooze", DisplayOnScreen: true, Handler: func() error {
			if a.onSnooze != nil {
				a.onSnooze()
			}
			return nil
		}},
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

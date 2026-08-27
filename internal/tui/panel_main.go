package tui

import (
	"github.com/4ltena/projstat/internal/tui/render"
	"github.com/4ltena/projstat/internal/tui/state"
)

// Main is the pure-reflection detail panel. It holds no cursor and no
// selection logic of its own — what it shows is set from outside, once per
// frame, by dashboard.resolveMain reading whichever side panel currently has
// focus. This is the one property that must not slip: the moment Main grows
// its own MoveDown/MoveUp or its own idea of "what's selected", it stops
// being a reflection and starts being a fifth list.
type Main struct {
	row state.Row
	has bool
}

func NewMain() *Main { return &Main{} }

func (m *Main) Key() string          { return "main" }
func (m *Main) Title() string        { return "[0] Detail" }
func (m *Main) Kind() Kind           { return KindMain }
func (m *Main) Bindings() BindingSet { return nil }

// SetRow points Main at the row it reflects.
func (m *Main) SetRow(r state.Row) { m.row, m.has = r, true }

// Clear is what "nothing is selected" looks like — an empty side panel, or a
// selection (e.g. a secondary session sharing a project) that resolves to no
// row at all.
func (m *Main) Clear() { m.row, m.has = state.Row{}, false }

func (m *Main) Render(_ state.Snapshot, w, h int) []string {
	if !m.has {
		return emptyLines("nothing selected", w, h)
	}
	return render.Detail(m.row, w)
}

func (m *Main) Selected() string { return m.row.Path }

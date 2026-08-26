package tui

// Side-panel width bounds.
//
// lazygit measured at 200 columns splits 67/133, roughly one to two. A cmux
// right-hand pane is closer to 80-100 columns, where a third is too narrow to
// read a path in, so the floor matters more than the ratio.
const (
	MinSideWidth = 24
	MaxSideWidth = 48
	sideFraction = 3 // one third
)

// Layout owns which context has focus and how the columns divide.
type Layout struct {
	sides   []Context
	main    Context
	focused int // index into sides; -1 means the main panel has focus
}

func NewLayout(sides []Context, main Context) *Layout {
	return &Layout{sides: sides, main: main, focused: 0}
}

// SideWidth divides the available columns, clamped so the side never collapses
// and never takes over.
func (l *Layout) SideWidth(total int) int {
	w := total / sideFraction
	if w < MinSideWidth {
		w = MinSideWidth
	}
	if w > MaxSideWidth {
		w = MaxSideWidth
	}
	// Never leave the main panel narrower than the side.
	if w >= total-w && total > 2*MinSideWidth {
		w = total/2 - 1
	}
	return w
}

// Sides exposes the side panels in display order.
func (l *Layout) Sides() []Context { return l.sides }

// Main is the panel the side selection reflects into.
func (l *Layout) Main() Context { return l.main }

// Focused is the context receiving keys.
func (l *Layout) Focused() Context {
	if l.focused < 0 || l.focused >= len(l.sides) {
		return l.main
	}
	return l.sides[l.focused]
}

// FocusedIndex is the raw index backing Focused: -1 when the main panel has
// focus, otherwise an index into Sides(). VisibleSides needs this — it
// operates on the index, not the Context, so a screen mode restricted to one
// panel knows which one.
func (l *Layout) FocusedIndex() int { return l.focused }

// FocusIndex selects a side panel by its one-based [N] label.
func (l *Layout) FocusIndex(n int) bool {
	if n < 1 || n > len(l.sides) {
		return false
	}
	l.focused = n - 1
	return true
}

// Focus selects a context by key.
func (l *Layout) Focus(key string) bool {
	for i, c := range l.sides {
		if c.Key() == key {
			l.focused = i
			return true
		}
	}
	if l.main != nil && l.main.Key() == key {
		l.focused = -1
		return true
	}
	return false
}

// FocusMain hands keys to the main panel, which is what enter does.
func (l *Layout) FocusMain() { l.focused = -1 }

func (l *Layout) Next() {
	if len(l.sides) == 0 {
		return
	}
	l.focused = (l.focused + 1 + len(l.sides)) % len(l.sides)
}

func (l *Layout) Prev() {
	if len(l.sides) == 0 {
		return
	}
	l.focused = (l.focused - 1 + len(l.sides)) % len(l.sides)
}

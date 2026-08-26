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

	// modal is a KindPopup context that, while set, takes focus ahead of
	// sides/main entirely — Task 15's search/filter prompt is the first
	// user of this: handleKey's "focused context claims first" routing
	// (see app.go's own doc comment) is what lets it shadow even normally
	// global keys like q, simply by being what Focused() returns.
	modal Context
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
	if l.modal != nil {
		return l.modal
	}
	if l.focused < 0 || l.focused >= len(l.sides) {
		return l.main
	}
	return l.sides[l.focused]
}

// Underlying is Focused ignoring any active modal — the side or main panel
// a modal was opened on top of. Callers that need "what should the main
// panel reflect, or which panel's cyan/green frame is this, right now"
// use this instead of Focused, so that panel does not appear to go
// unfocused or blank the instant a search/filter prompt takes modal focus
// over it.
func (l *Layout) Underlying() Context {
	if l.focused < 0 || l.focused >= len(l.sides) {
		return l.main
	}
	return l.sides[l.focused]
}

// SetModal gives ctx focus ahead of every side and main panel, until
// ClearModal. It does not touch l.focused, so clearing the modal restores
// focus to whichever side or main panel had it before — the target a
// search or filter prompt was opened against.
func (l *Layout) SetModal(ctx Context) { l.modal = ctx }

// ClearModal releases modal focus back to l.focused.
func (l *Layout) ClearModal() { l.modal = nil }

// Modal is the current modal context, or nil when none is active.
func (l *Layout) Modal() Context { return l.modal }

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

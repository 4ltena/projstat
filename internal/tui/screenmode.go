package tui

// ScreenMode is how much of the board is on screen at once.
//
// This exists because a cmux right-hand pane is around 80 columns, where four
// framed panels beside a main panel leaves nothing readable. lazygit answers
// the same problem the same way, and the muscle memory transfers.
type ScreenMode int

const (
	ScreenNormal ScreenMode = iota // every side panel, plus the main panel
	ScreenHalf                     // the focused side panel, plus the main panel
	ScreenFull                     // the focused panel alone
)

func (m ScreenMode) Next() ScreenMode { return (m + 1) % 3 }
func (m ScreenMode) Prev() ScreenMode { return (m + 2) % 3 }

func (m ScreenMode) String() string {
	switch m {
	case ScreenHalf:
		return "half"
	case ScreenFull:
		return "full"
	default:
		return "normal"
	}
}

// VisibleSides is which side panels to draw.
func VisibleSides(mode ScreenMode, sides []Context, focused int) []Context {
	if mode == ScreenNormal {
		return sides
	}
	if focused < 0 || focused >= len(sides) {
		return nil
	}
	return sides[focused : focused+1]
}

// ShowMain reports whether the main panel is drawn.
func ShowMain(mode ScreenMode) bool { return mode != ScreenFull }

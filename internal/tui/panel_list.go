package tui

// Every side panel is a list with a cursor. What differs between them is which
// rows they list and what the main panel shows for the selected one.

import (
	"fmt"

	"github.com/4ltena/projstat/internal/tui/render"
	"github.com/4ltena/projstat/internal/tui/state"
)

// list is the shared cursor-and-viewport behaviour.
type list struct {
	cursor int
	top    int
	count  int
	number int
	name   string
}

func (l *list) MoveDown() { l.cursor++ }
func (l *list) MoveUp()   { l.cursor-- }
func (l *list) MoveTop()  { l.cursor = 0 }
func (l *list) MoveEnd()  { l.cursor = l.count - 1 }

// clamp keeps the cursor and the viewport inside the data. It runs at render
// time because the data can shrink underneath a cursor between frames.
func (l *list) clamp(count, height int) {
	l.count = count
	if l.cursor >= count {
		l.cursor = count - 1
	}
	if l.cursor < 0 {
		l.cursor = 0
	}
	if height <= 0 {
		return
	}
	if l.cursor < l.top {
		l.top = l.cursor
	}
	if l.cursor >= l.top+height {
		l.top = l.cursor - height + 1
	}
	if l.top < 0 {
		l.top = 0
	}
}

// Title renders "[N] Name" plus the live position, which lazygit puts in the
// bottom-right of every list frame.
func (l *list) Title() string {
	if l.count == 0 {
		return fmt.Sprintf("[%d] %s", l.number, l.name)
	}
	return fmt.Sprintf("[%d] %s  %d of %d", l.number, l.name, l.cursor+1, l.count)
}

func (l *list) Kind() Kind { return KindSide }

// window returns the visible slice of rows.
func (l *list) window(rows []state.Row, height int) []state.Row {
	end := l.top + height
	if end > len(rows) {
		end = len(rows)
	}
	if l.top > end {
		return nil
	}
	return rows[l.top:end]
}

// emptyLines is what a panel shows when it has nothing, padded to width.
func emptyLines(message string, w, h int) []string {
	out := []string{render.Pad(message, w)}
	for len(out) < h {
		out = append(out, render.Pad("", w))
	}
	return out
}

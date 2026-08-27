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

	// search is this panel's own "/" state — see search.go's doc comment on
	// why it never removes a row. searching is true from "/" until Esc
	// (composing or confirmed); confirmed is true only after Enter, which is
	// what gates n/N and the cyan border (paintBorders in app.go).
	search    Search
	searching bool
	confirmed bool
}

func (l *list) MoveDown() { l.cursor++ }
func (l *list) MoveUp()   { l.cursor-- }
func (l *list) MoveTop()  { l.cursor = 0 }
func (l *list) MoveEnd()  { l.cursor = l.count - 1 }

// SetCursor points the cursor directly at a row index — how a confirmed or
// in-progress search jumps to a match, as opposed to MoveDown/MoveUp's
// one-row-at-a-time user-driven movement.
func (l *list) SetCursor(i int) {
	if i < 0 {
		return
	}
	l.cursor = i
}

// setSearching records s as this panel's own search and jumps the cursor to
// its current match, if any — called on every keystroke while composing
// (confirmed=false) and once more on Enter (confirmed=true, which is what
// turns the border cyan and activates n/N; see searchBindings below).
func (l *list) setSearching(s Search, confirmed bool) {
	l.searching = true
	l.confirmed = confirmed
	l.search = s
	if row := s.Row(); row >= 0 {
		l.SetCursor(row)
	}
}

// clearSearching is Esc: the search is gone entirely, not merely
// unconfirmed.
func (l *list) clearSearching() {
	l.searching = false
	l.confirmed = false
	l.search = Search{}
}

// SearchConfirmed reports whether this panel currently has a confirmed (not
// merely in-progress) search — the cyan-border and n/N gate.
func (l *list) SearchConfirmed() bool { return l.searching && l.confirmed }

// resyncSearch re-derives Matches against rows (this panel's current rows —
// see dashboard.resyncSearches, app.go, for why that is not always literally
// SearchRows() — after a snapshot replacement may have reordered them)
// without moving the cursor — restorePositions has already placed it
// correctly by row identity (see cursorPanel/rowLister); this only keeps
// n/N and the match counter accurate from here. Current is re-aligned to
// whichever match sits at or after the (already-restored) cursor position,
// so n/N continues forward from where the user is rather than jumping back
// to Matches[0]. A no-op unless a confirmed search is actually running.
func (l *list) resyncSearch(rows []string) {
	if !l.searching || !l.confirmed {
		return
	}
	l.search = NewSearch(l.search.Term, rows)
	for i, idx := range l.search.Matches {
		if idx >= l.cursor {
			l.search.Current = i
			return
		}
	}
	if n := len(l.search.Matches); n > 0 {
		l.search.Current = n - 1
	}
}

// SearchStatusText is the footer line while this panel's search is
// confirmed.
func (l *list) SearchStatusText() string { return l.search.Status() }

// searchBindings appends n/N (and Esc, to clear a confirmed search) to a
// panel's own Bindings(), unconditionally: they are always declared — so
// TestEveryDeclaredKeyIsReachable can enumerate them without a live search
// in progress — and each Handler is a no-op unless this panel actually has
// a confirmed search running. None set DisplayOnScreen: while a search is
// confirmed, the footer shows Search.Status() instead of the normal
// keybinding hints (see app.go's footerText), which already says n/N are
// live; advertising "n:next match" on every panel all the time, confirmed
// search or not, would be a lie the rest of the time.
func (l *list) searchBindings(bs BindingSet) BindingSet {
	return append(bs,
		Binding{Keys: []string{"n"}, Description: "next match", Handler: l.searchNext},
		Binding{Keys: []string{"N"}, Description: "prev match", Handler: l.searchPrev},
		Binding{Keys: []string{"Esc"}, Description: "clear search", Handler: l.searchClear},
	)
}

func (l *list) searchNext() error {
	if !l.confirmed {
		return nil
	}
	l.search = l.search.Next()
	if row := l.search.Row(); row >= 0 {
		l.SetCursor(row)
	}
	return nil
}

func (l *list) searchPrev() error {
	if !l.confirmed {
		return nil
	}
	l.search = l.search.Prev()
	if row := l.search.Row(); row >= 0 {
		l.SetCursor(row)
	}
	return nil
}

func (l *list) searchClear() error {
	if !l.searching {
		return nil
	}
	l.clearSearching()
	return nil
}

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

// RowAtOffset translates a 0-based row offset within this panel's own
// visible content area (0 = the first drawn line) into an absolute row
// index — the inverse of window()'s own l.top slicing, used to let a mouse
// hover move the cursor to whatever row is under the pointer. ok is false
// for an offset outside [0, currently-visible row count) — a hover below
// the last real row into blank padding, or a negative offset.
func (l *list) RowAtOffset(offset int) (int, bool) {
	if offset < 0 {
		return 0, false
	}
	idx := l.top + offset
	if idx < 0 || idx >= l.count {
		return 0, false
	}
	return idx, true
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

package tui

import (
	"strings"

	"github.com/4ltena/projstat/internal/tui/render"
	"github.com/4ltena/projstat/internal/tui/state"
)

// HelpSection is one group on the ? screen.
type HelpSection struct {
	Title    string
	Bindings []Binding
}

// HelpSections groups every binding for the ? screen, in lazygit's three
// groups.
//
// Unlike the bottom bar, this lists bindings regardless of DisplayOnScreen:
// the point of ? is to find the keys that are not advertised anywhere else.
func HelpSections(local, global, nav BindingSet) []HelpSection {
	var out []HelpSection
	add := func(title string, set BindingSet) {
		if len(set) == 0 {
			return
		}
		out = append(out, HelpSection{Title: title, Bindings: []Binding(set)})
	}
	add("Local", local)
	add("Global", global)
	add("Navigation", nav)
	return out
}

// helpLines formats sections into lines exactly w columns wide: a blank
// separator plus the section title, then each binding as "key  description"
// — the same "key:description" idea the status bar's own field() (in
// statusbar.go) uses, one per line here instead of joined onto one, since a
// full screen has room to spell every binding out instead of abbreviating
// it.
func helpLines(sections []HelpSection, w int) []string {
	var out []string
	for i, sec := range sections {
		if i > 0 {
			out = append(out, render.Pad("", w))
		}
		out = append(out, render.Pad(sec.Title, w))
		for _, b := range sec.Bindings {
			out = append(out, render.Pad("  "+strings.Join(b.Keys, "/")+"  "+b.Description, w))
		}
	}
	return out
}

// helpScreen is the modal Context "?" opens (see dashboard.openHelp/toggleHelp
// in app.go): while it holds Layout's modal focus, its own Bindings() (Esc,
// ?, q) claim those keys ahead of chromeKeys and GlobalKeys — see handleKey's
// own "the focused context claims first" routing (app.go's doc comment) —
// which is what keeps a panel beneath from acting on a keystroke meant to
// close the screen, and what lets q close the screen instead of quitting
// projstat while it is open, the same shadowing trick prompt.go already
// relies on for "/" and Ctrl+S.
//
// It also implements the same MoveDown/MoveUp contract every list panel does
// (see panel_list.go's list and app.go's moveFocused), so j/k/Up/Down reach
// it through handleKey's existing mover fallback instead of a second
// movement mechanism.
type helpScreen struct {
	close    func()
	scrollBy func(delta int)
}

func newHelpScreen(close func(), scrollBy func(delta int)) *helpScreen {
	return &helpScreen{close: close, scrollBy: scrollBy}
}

func (h *helpScreen) Key() string                              { return "help" }
func (h *helpScreen) Title() string                            { return "Keybindings" }
func (h *helpScreen) Kind() Kind                               { return KindPopup }
func (h *helpScreen) Selected() string                         { return "" }
func (h *helpScreen) Render(state.Snapshot, int, int) []string { return nil }

func (h *helpScreen) MoveDown() { h.scrollBy(1) }
func (h *helpScreen) MoveUp()   { h.scrollBy(-1) }

// Bindings covers only the keys the ? screen itself uses: Esc, ?, and q all
// close it — every one of the board's usual "get me out of here" keys
// should work here too, not just the one that opened it — and j/k/Up/Down
// scroll it via the mover fallback (Handler left nil, same as every list
// panel's own movement bindings).
//
// Declaring "?" here again, in the same scope chromeKeys() also declares it
// in, is not the duplicate BindingSet.Validate rejects: Validate only
// rejects a key declared twice within one scope, and this BindingSet and
// chromeKeys()'s are two different scopes — this one is only ever consulted
// while the help screen itself has modal focus (see handleKey's routing),
// exactly the same way Esc already means something different to the
// search/filter prompt (prompt.go) than it means to a list panel's own
// confirmed-search clear (panel_list.go's searchBindings).
func (h *helpScreen) Bindings() BindingSet {
	closeHandler := func() error { h.close(); return nil }
	return BindingSet{
		{Keys: []string{"Esc"}, Description: "close", Handler: closeHandler},
		{Keys: []string{"?"}, Description: "close", Handler: closeHandler},
		{Keys: []string{"q"}, Description: "close", Handler: closeHandler},
		{Keys: []string{"j", "Down"}, Description: "scroll down"},
		{Keys: []string{"k", "Up"}, Description: "scroll up"},
	}
}

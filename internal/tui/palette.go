package tui

import (
	"strings"

	"github.com/4ltena/projstat/internal/tui/state"
)

// PaletteEntry is one action reachable by name rather than by key.
type PaletteEntry struct {
	Label   string
	Keys    []string
	Handler func() error
}

// PaletteEntries flattens every scope into one searchable list.
//
// This is the escape hatch for actions that have no key, and for the ones
// whose key nobody remembers. Every action belongs here, including those the
// bottom bar and the ? screen both show.
func PaletteEntries(scopes ...BindingSet) []PaletteEntry {
	var out []PaletteEntry
	for _, set := range scopes {
		for _, b := range set {
			out = append(out, PaletteEntry{
				Label: b.Description, Keys: b.Keys, Handler: b.Handler,
			})
		}
	}
	return out
}

// FilterPalette narrows by substring, case-insensitively.
func FilterPalette(entries []PaletteEntry, query string) []PaletteEntry {
	if query == "" {
		return entries
	}
	needle := strings.ToLower(query)
	out := make([]PaletteEntry, 0, len(entries))
	for _, e := range entries {
		if strings.Contains(strings.ToLower(e.Label), needle) {
			out = append(out, e)
		}
	}
	return out
}

// palette is the modal Context ":" opens (see dashboard.openPalette in
// app.go) — the third layer this task's own brief describes: the bottom bar
// advertises a handful of bindings, "?" lists everything bound, and this
// reaches everything at all, bound or not.
//
// It embeds list (panel_list.go) for the cursor/scroll bookkeeping every
// side panel already uses — clamp/window's "adjust freely, clamp at render
// time" idiom, see list's own doc comment — rather than building a second
// windowing mechanism, and it composes a *prompt (prompt.go) for the query
// buffer rather than rebuilding it: the search/filter prompt already solves
// composing text, accepting Japanese, and routing every rune (including the
// letter q) as a character rather than a bound key.
//
// Unlike the search/filter prompt, the embedded *prompt's own Bindings()
// (Backspace, Enter, Esc) are never what actually governs a keypress here:
// dashboard.openPalette hands *palette itself — not p.query — to
// Layout.SetModal, so handleKey's "focused context claims first" routing
// (app.go's own doc comment) consults palette.Bindings() below, and Enter
// there means "run the highlighted entry", not "confirm this buffer as a
// search term". p.query's own Bindings() are simply never reached.
type palette struct {
	list

	query    *prompt
	entries  []PaletteEntry
	filtered []PaletteEntry

	// run is called once Enter is pressed with at least one match, with the
	// entry under the cursor. close is called on Esc, and — by run's own
	// caller (dashboard.runPaletteEntry) — before running the confirmed
	// entry's Handler at all, so the overlay is already gone by the time a
	// Handler that itself opens another modal (starting a search, say) runs.
	run   func(PaletteEntry)
	close func()
}

// newPalette builds a palette over entries, already unfiltered (query "").
func newPalette(entries []PaletteEntry, run func(PaletteEntry), closeFn func()) *palette {
	p := &palette{entries: entries, filtered: entries, run: run, close: closeFn}
	p.query = newPrompt(":", func(term string) {
		p.filtered = FilterPalette(p.entries, term)
		p.cursor = 0
	}, nil, nil)
	return p
}

func (p *palette) Key() string                              { return "palette" }
func (p *palette) Title() string                            { return "Command Palette" }
func (p *palette) Kind() Kind                               { return KindPopup }
func (p *palette) Selected() string                         { return "" }
func (p *palette) Render(state.Snapshot, int, int) []string { return nil }

// InsertRune is handleKey's textInput catch-all target (app.go): every
// ordinary typed rune — Japanese included — reaches the query buffer this
// way, never through a declared Binding, exactly the same path the
// search/filter prompt already relies on (see prompt.InsertRune's own doc
// comment for why no static Keys list could enumerate that alphabet).
func (p *palette) InsertRune(r rune) { p.query.InsertRune(r) }

// Bindings covers only the keys composing a query and running an entry
// need. Up and Down move the cursor through moveFocused's existing mover
// fallback (app.go) — the same mechanism every side panel's own j/k already
// uses, since list (embedded above) already implements MoveDown/MoveUp —
// deliberately declared as Up/Down alone, never j/k: this box also accepts
// arbitrary text, and a fragment like "workspace" contains a "k" that must
// reach InsertRune, not steal the cursor.
func (p *palette) Bindings() BindingSet {
	return BindingSet{
		{Keys: []string{"Backspace"}, Handler: func() error { p.query.backspace(); return nil }},
		{Keys: []string{"Down"}, Description: "next"},
		{Keys: []string{"Up"}, Description: "previous"},
		{Keys: []string{"Enter"}, Description: "run", Handler: func() error { p.confirm(); return nil }},
		{Keys: []string{"Esc"}, Description: "close", Handler: func() error { p.close(); return nil }},
	}
}

// confirm is Enter: run whatever is under the cursor, if anything currently
// matches. dashboard.refreshPalette calls list.clamp every frame, which
// already keeps p.cursor inside [0, len(p.filtered)) whenever there is at
// least one match — this checks again directly rather than trusting that a
// frame has actually run since the filtered list last changed.
func (p *palette) confirm() {
	if p.cursor < 0 || p.cursor >= len(p.filtered) {
		return
	}
	if p.run != nil {
		p.run(p.filtered[p.cursor])
	}
}

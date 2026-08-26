package tui

import "github.com/4ltena/projstat/internal/tui/state"

// Kind classifies a context the way lazygit does, because focus rules and
// bottom-bar rules differ per kind rather than per panel.
//
// The classification is also what makes key scoping expressible: a
// KindGlobal context's bindings apply no matter what has focus (Ctrl+C to
// quit from anywhere is one), a KindPopup context is meant to suppress the
// bindings of whatever is beneath it while it has focus, and an ordinary
// context — one that owns a text field, say — can hold keys that would
// otherwise be global by simply having focus and being asked first. Nothing
// in this file wires that lookup order yet; there is no popup and no input
// field to wire it for. What Kind guarantees is that the lookup has enough
// information to do it later without changing this type.
type Kind int

const (
	KindSide Kind = iota
	KindMain
	KindPopup
	KindExtras
	KindGlobal
)

// GlobalKeys are the keys that end projstat from anywhere, regardless of
// which context has focus — the concrete instance of KindGlobal.
//
// tcell disables terminal signal generation under raw mode, so Ctrl+C
// arrives as an ordinary key event rather than SIGINT, and stays unbound
// unless something binds it explicitly; declaring it here means the wiring
// added in a later task only has to consult this set rather than having to
// remember Ctrl+C on its own.
//
// The key is declared as "Ctrl+C", the spelling tcell's EventKey.Name()
// actually returns for a real keypress — not "Ctrl-C", the hyphenated form
// tcell's own internal KeyNames table uses, which Name() rewrites to a plus
// once ModCtrl is set (see canonicalKey; MatchKey accepts either spelling
// regardless, but the canonical one is written here so a reader isn't misled
// by the declaration itself).
//
// Handler is left nil: wiring it needs the *tview.Application to stop, which
// this package does not construct yet.
var GlobalKeys = BindingSet{
	{Keys: []string{"q", "Ctrl+C"}, Description: "quit", DisplayOnScreen: true},
}

// Context is one addressable region of the UI: its own state, its own
// bindings, and its own rendering.
type Context interface {
	// Key is the stable identifier used by focus and tests.
	Key() string
	// Title is the framed heading, including the [N] prefix for side panels.
	Title() string
	Kind() Kind
	// Bindings are active only while this context has focus, except for
	// KindGlobal, which is always active.
	Bindings() BindingSet
	// Render returns exactly the lines to draw, each exactly w columns wide.
	Render(s state.Snapshot, w, h int) []string
	// Selected is the row the main panel reflects, or "" when this context has
	// no selection.
	Selected() string
}

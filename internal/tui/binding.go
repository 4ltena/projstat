package tui

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
)

// Binding is one key and what it does, declared as data so the bottom bar and
// the ? screen can be generated from the same source the handler comes from.
//
// Declaring the description next to the handler is what keeps the two from
// drifting: a bar built from a separate list goes stale the first time a key
// changes.
type Binding struct {
	Keys []string

	// Handler runs on tview's single-threaded event loop and must return
	// promptly: while it is running, no other key is processed and nothing
	// redraws. Work that can take real time — a later task's report
	// regeneration, say — must not run inline here: it starts its own
	// goroutine, reports progress and outcome through the command log, and
	// redraws by going through the application's queued-update mechanism
	// rather than by blocking this call. In that case the error Handler
	// returns means "could not start the work", not "the work finished" —
	// Handler itself still has to return quickly either way.
	Handler func() error

	Description string
	Tooltip     string

	// DisplayOnScreen selects the small subset shown on the bottom bar. The ?
	// screen shows everything regardless.
	DisplayOnScreen bool
}

// BindingSet is one scope's bindings, in the order they should be shown.
type BindingSet []Binding

// Displayed is the subset the bottom bar draws, in declaration order.
func (s BindingSet) Displayed() []Binding {
	out := make([]Binding, 0, len(s))
	for _, b := range s {
		if b.DisplayOnScreen {
			out = append(out, b)
		}
	}
	return out
}

// Validate reports a key bound twice in one scope. Silently shadowing a key is
// the failure mode that is hardest to notice at runtime.
func (s BindingSet) Validate() error {
	seen := map[string]string{}
	for _, b := range s {
		for _, k := range b.Keys {
			ck := canonicalKey(k)
			if prev, ok := seen[ck]; ok {
				return fmt.Errorf("key %q is bound to both %q and %q", k, prev, b.Description)
			}
			seen[ck] = b.Description
		}
	}
	return nil
}

// MatchKey reports whether name is one of b's keys.
func MatchKey(b Binding, name string) bool {
	name = canonicalKey(name)
	for _, k := range b.Keys {
		if canonicalKey(k) == name {
			return true
		}
	}
	return false
}

// KeyName is the canonical string an incoming *tcell.EventKey matches against
// a Binding's declared Keys — the one piece missing before app.go could wire
// real key events at all.
//
// A Binding is declared by name — "j", "Down", "Ctrl+C" — and those names are
// exactly what EventKey.Name() returns for anything with an entry in
// tcell's own KeyNames table: arrows, Tab, Backtab, Ctrl-anything, Enter,
// Esc. But KeyNames has no entry for a plain, unmodified letter, digit, or
// symbol — j, k, q, s, a, 1 through 4, +, _, every single-character key this
// board binds — so Name() falls through to its own "no name" branch and
// returns "Rune[j]" instead of "j". A Binding declared "j" would then never
// match a real (or simulated) keypress of the letter j; it would just look
// like it worked because MatchKey's own tests call it with the literal
// string "j" directly, never with a constructed event. This function is what
// closes that gap: for a KeyRune event, the rune itself IS the name; for
// everything else, tcell's own Name() already gets it right.
func KeyName(ev *tcell.EventKey) string {
	if ev.Key() == tcell.KeyRune {
		return string(ev.Rune())
	}
	return ev.Name()
}

// canonicalKey normalizes the one spelling ambiguity tcell itself produces:
// its KeyNames table spells a control combination with a hyphen ("Ctrl-C"),
// but EventKey.Name() rewrites that to a plus ("Ctrl+C") whenever ModCtrl is
// actually set on the event — which for a real keypress, it always is; the
// hyphen form only survives when mod is ModNone, which is not how these
// arrive. A binding declared with either spelling, or a key name arriving in
// either spelling, must compare equal so a key never silently fails to
// match — declaring the wrong form doesn't error, it just never fires.
func canonicalKey(s string) string {
	if strings.HasPrefix(s, "Ctrl-") {
		return "Ctrl+" + s[len("Ctrl-"):]
	}
	return s
}

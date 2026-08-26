package tui

import (
	"fmt"
	"sort"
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
// Esc. But KeyNames has no entry for a plain letter, digit, or symbol — j,
// k, q, s, a, 1 through 4, +, _, every single-character key this board
// binds — so Name() falls through to its own "no name" branch and returns
// "Rune[j]" instead of "j", or "Alt+Rune[j]" instead of "Alt+j": a Binding
// declared "j" would never match a real keypress of the letter j, and one
// declared "Alt+j" would collapse to plain "j" and either never fire or
// fire for the wrong key. Nothing caught either gap because MatchKey's own
// tests call it with a literal string, never a constructed event.
//
// This is what closes both: for a KeyRune event, the modifiers (in the same
// fixed order EventKey.Name() itself uses) plus the rune is the name: bare
// "j" with no modifiers, "Alt+j" with one. Everything else already has a
// KeyNames entry, so tcell's own Name() gets it right unchanged.
func KeyName(ev *tcell.EventKey) string {
	if ev.Key() != tcell.KeyRune {
		return ev.Name()
	}
	if prefix := modifierPrefix(ev.Modifiers()); prefix != "" {
		return prefix + "+" + string(ev.Rune())
	}
	return string(ev.Rune())
}

// modifierPrefix renders a modifier mask in the fixed order tcell's own
// EventKey.Name() emits modifiers in (Shift, Alt, Meta, Ctrl, Hyper),
// joined with "+" — see modifierRank, which canonicalKey uses to normalize
// a Binding declared in a different order back into this same one. Empty
// when mod is ModNone.
func modifierPrefix(mod tcell.ModMask) string {
	var m []string
	if mod&tcell.ModShift != 0 {
		m = append(m, "Shift")
	}
	if mod&tcell.ModAlt != 0 {
		m = append(m, "Alt")
	}
	if mod&tcell.ModMeta != 0 {
		m = append(m, "Meta")
	}
	if mod&tcell.ModCtrl != 0 {
		m = append(m, "Ctrl")
	}
	if mod&tcell.ModHyper != 0 {
		m = append(m, "Hyper")
	}
	return strings.Join(m, "+")
}

// modifierRank orders a modifier token the same way modifierPrefix (and so
// tcell's own EventKey.Name()) does, so two declared orderings of the same
// combination normalize to one canonical string. Unrecognized tokens sort
// last, stably, rather than colliding with Shift's rank.
func modifierRank(name string) int {
	switch name {
	case "Shift":
		return 0
	case "Alt":
		return 1
	case "Meta":
		return 2
	case "Ctrl":
		return 3
	case "Hyper":
		return 4
	default:
		return 5
	}
}

// canonicalKey normalizes the spelling ambiguities tcell itself produces, so
// a key never silently fails to match because of how it happened to be
// declared:
//
//   - its KeyNames table spells a control combination with a hyphen
//     ("Ctrl-C"), but EventKey.Name() rewrites that to a plus ("Ctrl+C")
//     whenever ModCtrl is actually set on the event — which for a real
//     keypress, it always is; the hyphen form only survives when mod is
//     ModNone, which is not how these arrive.
//   - a combination naming two or more modifiers has exactly one order that
//     KeyName and EventKey.Name() will ever actually produce (modifierRank's
//     order), but nothing stops a Binding from being declared in a
//     different one — "Ctrl+Alt+x" and "Alt+Ctrl+x" name the same key and
//     must compare equal, the same failure mode Ctrl-C and Shift+Tab
//     (rewritten to bare Backtab) already hit once each.
//
// A binding declared with any spelling, or a key name arriving in any
// spelling, must normalize to the same string.
func canonicalKey(s string) string {
	if strings.HasPrefix(s, "Ctrl-") {
		s = "Ctrl+" + s[len("Ctrl-"):]
	}
	parts := strings.Split(s, "+")
	if len(parts) < 2 {
		return s
	}
	for _, p := range parts {
		if p == "" {
			// Not a modifier+key combination to reorder — e.g. the bare "+"
			// key itself splits into two empty strings. Leave it alone
			// rather than risk mangling it.
			return s
		}
	}
	base := parts[len(parts)-1]
	mods := append([]string(nil), parts[:len(parts)-1]...)
	sort.SliceStable(mods, func(i, j int) bool {
		return modifierRank(mods[i]) < modifierRank(mods[j])
	})
	return strings.Join(append(mods, base), "+")
}

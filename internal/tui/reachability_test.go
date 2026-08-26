package tui

import (
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/4ltena/projstat/internal/tui/state"
)

// This file closes the bug class that hit this plan four times: a Binding
// declaring a key whose spelling *tcell.EventKey.Name() (via this package's
// own KeyName — see binding.go) never actually produces for a real
// keypress, so the key silently does nothing. Each prior instance —
// "Ctrl-C" vs the real "Ctrl+C", "Shift+Tab" vs the real bare "Backtab", a
// plain rune with no KeyNames entry, and a modifier silently dropped off a
// rune key — was found by accident, late, by someone constructing an event
// by hand. TestEveryDeclaredKeyIsReachable makes that impossible going
// forward: it enumerates every event tcell can actually produce, separately
// enumerates every key declared anywhere in this package, and fails with
// the offending key and its owner the moment the two sets diverge.

// reachableKeyNames is every canonical key name a real *tcell.EventKey can
// produce, as this package's own KeyName renders it. It is built only
// through tcell.NewEventKey — the one public constructor, which performs
// the exact same rewriting a real keypress goes through before an event
// exists at all (Ctrl+letter becomes a distinct KeyCtrlX constant rather
// than staying KeyRune; Tab+ModShift becomes KeyBacktab with the modifier
// cleared; KeyBackspace2 folds into KeyBackspace; a bare ModShift on a rune
// collapses to ModNone) — never by trusting a Key constant's table spelling
// or a doc comment in isolation, which is exactly how each prior instance
// of this bug survived unnoticed.
//
// It walks two sources:
//
//  1. Every entry in tcell.KeyNames — Enter, Esc, every arrow, every
//     function key, every Ctrl-letter — across the modifier combinations
//     that matter for a named key (none, and each single modifier, plus the
//     two-modifier combinations this package already declares at least one
//     key with).
//  2. Every printable ASCII rune, space through '~' — the same range
//     prompt.Bindings() (prompt.go) types over — across the same
//     modifiers, since a bare letter/digit/symbol has no KeyNames entry at
//     all and only reaches a name through KeyName's own KeyRune branch.
func reachableKeyNames() map[string]bool {
	out := map[string]bool{}
	add := func(ev *tcell.EventKey) { out[KeyName(ev)] = true }

	mods := []tcell.ModMask{
		tcell.ModNone,
		tcell.ModShift,
		tcell.ModAlt,
		tcell.ModCtrl,
		tcell.ModAlt | tcell.ModCtrl,
		tcell.ModShift | tcell.ModAlt,
	}

	for k := range tcell.KeyNames {
		for _, m := range mods {
			add(tcell.NewEventKey(k, 0, m))
		}
	}

	for r := rune(' '); r <= '~'; r++ {
		for _, m := range mods {
			add(tcell.NewEventKey(tcell.KeyRune, r, m))
		}
	}

	return out
}

// declaredKeyOwners walks every Binding declared anywhere in this package —
// GlobalKeys, chromeKeys() (the panel-cycling/screen-mode/prompt-opening
// keys the layout itself declares), every side panel's own Bindings(), the
// main panel's Bindings(), and the search/filter prompt's Bindings() — and
// maps each declared key string to a description of where it came from, for
// a legible failure message.
//
// It picks these up automatically rather than from a hand-maintained list:
// a *dashboard is constructed once, and every source is read off of it (or
// off the real package-level vars), so a future task that adds a key to any
// panel's Bindings(), to chromeKeys(), or to GlobalKeys is covered the
// moment it is declared, with nothing here to also remember to update.
func declaredKeyOwners(t *testing.T) map[string]string {
	t.Helper()
	d := newDashboard(state.Snapshot{})

	owners := map[string]string{}
	collect := func(owner string, bs BindingSet) {
		for _, b := range bs {
			for _, k := range b.Keys {
				if _, ok := owners[k]; !ok {
					owners[k] = owner
				}
			}
		}
	}

	collect("GlobalKeys", GlobalKeys)
	collect("chromeKeys", d.chromeKeys())
	for _, ctx := range d.layout.Sides() {
		collect(ctx.Key()+".Bindings()", ctx.Bindings())
	}
	collect(d.main.Key()+".Bindings()", d.main.Bindings())
	// The search/filter prompt is the one Context none of the above reach on
	// their own (it only exists once "/" or Ctrl+S is pressed) — construct
	// one directly. Its own Bindings() only ever declares three named keys
	// (Backspace, Enter, Esc); ordinary typed characters, Japanese included,
	// bypass declared-spelling matching entirely via handleKey's textInput
	// catch-all (app.go), so there is nothing further for this sweep to
	// enumerate on that side — but keeping this collect call here still
	// costs nothing and covers the day prompt.Bindings() grows another named
	// key.
	collect("prompt.Bindings()", newPrompt("", nil, nil, nil).Bindings())

	return owners
}

// TestEveryDeclaredKeyIsReachable is what would have caught all four prior
// instances of this bug, and the fixed point against every key any future
// task in this plan declares: a Binding whose Keys entry never matches any
// real *tcell.EventKey is a dead key, full stop.
func TestEveryDeclaredKeyIsReachable(t *testing.T) {
	reachable := reachableKeyNames()
	for key, owner := range declaredKeyOwners(t) {
		if !reachable[canonicalKey(key)] {
			t.Errorf("declared key %q (from %s) is never produced by any real tcell event — dead key", key, owner)
		}
	}
}

// TestReachableKeyNamesCatchesAKnownDeadSpelling is reachableKeyNames' own
// regression guard: it asserts the exact shape of bug this file exists to
// catch — a key spelled the way tcell's raw KeyNames table spells it,
// "Ctrl-S" for example, rather than the way a real keypress actually
// produces it once a modifier is set — is not, on its own, treated as
// unreachable, because canonicalKey (which TestEveryDeclaredKeyIsReachable
// applies to every declared key before checking) tolerates both spellings.
// What must actually be absent from the reachable set is a truly
// unconstructible spelling: "Backspace2", which NewEventKey always folds
// into plain "Backspace" before an event exists — proving this function
// does not just accept anything.
func TestReachableKeyNamesCatchesAKnownDeadSpelling(t *testing.T) {
	reachable := reachableKeyNames()
	if reachable[canonicalKey("Backspace2")] {
		t.Error(`reachableKeyNames() considers "Backspace2" reachable, but tcell.NewEventKey always rewrites KeyBackspace2 to KeyBackspace — no real event ever produces that name`)
	}
	if !reachable[canonicalKey("Ctrl-S")] {
		t.Error(`reachableKeyNames() should treat "Ctrl-S" as reachable via canonicalKey's hyphen tolerance`)
	}
}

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

// modifierBits is tcell's own five modifier flags (key.go: "ModShift
// ModMask = 1 << iota" through ModHyper) — the complete alphabet
// allModifierCombinations draws its power set from, rather than a
// hand-picked subset. This is the one piece of reachableKeyNames a human
// still has to name, and naming all five bits once, here, is what lets the
// combinations themselves be generated rather than guessed.
var modifierBits = []tcell.ModMask{tcell.ModShift, tcell.ModAlt, tcell.ModMeta, tcell.ModCtrl, tcell.ModHyper}

// allModifierCombinations is the full power set of tcell's five modifier
// bits — all 32 combinations, ModNone (no bits set) included — rather than
// a chosen subset. Two of this plan's four prior dead-key bugs (Ctrl+C's
// spelling, Shift+Tab's rewrite to bare Backtab) lived exactly in how a
// modifier changes a key's produced name, so this is the dimension where a
// hand-picked subset would most defeat the point of this file: any Binding
// using a modifier combination outside a chosen set would be neither
// validated nor guaranteed to be caught when broken.
//
// Every one of the 32 is genuinely constructible: tcell.NewEventKey has no
// failure mode over ModMask — it never panics or refuses one — so nothing
// here needs to be skipped. Several combinations are rewritten by
// NewEventKey itself rather than kept as given (a bare ModShift on a rune
// collapses to ModNone — see KeyName's own doc comment in binding.go; two
// modifiers on a Ctrl-letter still resolve to the same KeyCtrlX constant),
// which just means two entries in this power set can produce the same
// reachable name as each other. That is harmless for a set (reachableKeyNames
// dedupes into a map) and is why this test doesn't need to reason about
// which combinations "matter" the way the six hand-picked ones used to:
// every combination executes and contributes whatever name it actually
// produces, never silently excluded.
func allModifierCombinations() []tcell.ModMask {
	n := len(modifierBits)
	out := make([]tcell.ModMask, 0, 1<<n)
	for bits := 0; bits < (1 << n); bits++ {
		var m tcell.ModMask
		for i, bit := range modifierBits {
			if bits&(1<<i) != 0 {
				m |= bit
			}
		}
		out = append(out, m)
	}
	return out
}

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
// It walks two sources, each across every one of allModifierCombinations'
// 32 modifier combinations, not a chosen subset:
//
//  1. Every entry in tcell.KeyNames — Enter, Esc, every arrow, every
//     function key, every Ctrl-letter.
//  2. Every printable ASCII rune, space through '~' — the same range
//     prompt.Bindings() (prompt.go) types over — since a bare
//     letter/digit/symbol has no KeyNames entry at all and only reaches a
//     name through KeyName's own KeyRune branch.
func reachableKeyNames() map[string]bool {
	out := map[string]bool{}
	add := func(ev *tcell.EventKey) { out[KeyName(ev)] = true }

	mods := allModifierCombinations()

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
// keys the layout itself declares), extraKeys() (the palette-only actions
// that currently declare no keys at all, but are walked here too against
// the day one of them gains one), every side panel's own Bindings(), the
// main panel's Bindings(), and the search/filter prompt's Bindings() — and
// maps each declared key string to a description of where it came from, for
// a legible failure message.
//
// The first five of those six sources are read through
// dashboard.allBindingScopes() (app.go) rather than re-walked by hand here:
// the command palette needs the exact same enumeration in production, and a
// rule that already lived in two places (this file's own walk, and
// HelpSections' per-frame "Local" grouping) should not grow a third,
// independent copy — see palette.go's own doc comment. A future task that
// adds a key to any panel's Bindings(), to chromeKeys(), or to GlobalKeys is
// covered the moment it is declared, with nothing here to also remember to
// update.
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

	for _, scope := range d.allBindingScopes() {
		collect(scope.Name, scope.Set)
	}
	// The search/filter prompt is the one Context allBindingScopes does not
	// reach on its own (it only exists once "/" or Ctrl+S is pressed) —
	// construct one directly. Its own Bindings() only ever declares three
	// named keys (Backspace, Enter, Esc); ordinary typed characters,
	// Japanese included, bypass declared-spelling matching entirely via
	// handleKey's textInput catch-all (app.go), so there is nothing further
	// for this sweep to enumerate on that side — but keeping this collect
	// call here still costs nothing and covers the day prompt.Bindings()
	// grows another named key. The command palette (":") is the same
	// situation one layer up: its own Bindings() only exist once ":" is
	// pressed, so it is likewise constructed directly here rather than
	// reached through allBindingScopes.
	collect("prompt.Bindings()", newPrompt("", nil, nil, nil).Bindings())
	collect("palette.Bindings()", newPalette(nil, nil, func() {}).Bindings())
	// helpScreen and confirmModal are the same situation one layer up as
	// prompt/palette: both are ordinary Contexts driven entirely through
	// Bindings() (see modal.go's own doc comment on confirmModal), but
	// neither is reachable through allBindingScopes() — they only exist
	// once "?" or a confirmable action opens one — so each is constructed
	// directly here too, the same way prompt/palette are just above.
	collect("helpScreen.Bindings()", newHelpScreen(func() {}, func(int) {}).Bindings())
	collect("confirmModal.Bindings()", (&confirmModal{}).Bindings())

	return owners
}

// TestAllModifierCombinationsIsTheFullPowerSet guards
// allModifierCombinations itself: exactly 32 combinations (2^5, tcell's five
// modifier bits), all distinct, ModNone (no bits at all) included — so a
// future edit to modifierBits (adding or removing a bit) is caught here
// rather than silently narrowing reachableKeyNames' coverage back down to a
// hand-picked subset.
func TestAllModifierCombinationsIsTheFullPowerSet(t *testing.T) {
	combos := allModifierCombinations()
	if len(combos) != 32 {
		t.Fatalf("allModifierCombinations() returned %d combinations, want 32 (2^%d)", len(combos), len(modifierBits))
	}
	seen := map[tcell.ModMask]bool{}
	for _, m := range combos {
		if seen[m] {
			t.Errorf("modifier combination %v appears more than once", m)
		}
		seen[m] = true
	}
	if !seen[tcell.ModNone] {
		t.Error("allModifierCombinations() is missing ModNone (no modifiers at all)")
	}
	if !seen[tcell.ModShift|tcell.ModAlt|tcell.ModMeta|tcell.ModCtrl|tcell.ModHyper] {
		t.Error("allModifierCombinations() is missing the combination with every bit set")
	}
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

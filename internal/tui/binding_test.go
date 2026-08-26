package tui

import (
	"testing"

	"github.com/gdamore/tcell/v2"
)

func TestDisplayedKeepsOnlyOnScreenBindings(t *testing.T) {
	set := BindingSet{
		{Keys: []string{"o"}, Description: "open in cmux", DisplayOnScreen: true},
		{Keys: []string{"z"}, Description: "undo"},
		{Keys: []string{"?"}, Description: "keybindings", DisplayOnScreen: true},
	}
	got := set.Displayed()
	if len(got) != 2 {
		t.Fatalf("got %d, want 2: %+v", len(got), got)
	}
	if got[0].Keys[0] != "o" || got[1].Keys[0] != "?" {
		t.Errorf("order changed: %+v", got)
	}
}

func TestMatchKeyAcceptsAnyOfTheDeclaredKeys(t *testing.T) {
	b := Binding{Keys: []string{"j", "Down"}}
	for _, k := range []string{"j", "Down"} {
		if !MatchKey(b, k) {
			t.Errorf("MatchKey(%q) = false, want true", k)
		}
	}
	if MatchKey(b, "k") {
		t.Error("MatchKey(\"k\") = true, want false")
	}
}

func TestBindingSetRejectsDuplicateKeysWithinOneScope(t *testing.T) {
	set := BindingSet{
		{Keys: []string{"o"}, Description: "open"},
		{Keys: []string{"o"}, Description: "other"},
	}
	if err := set.Validate(); err == nil {
		t.Error("two bindings on 'o' in one scope must be an error")
	}
}

func TestBindingSetAcceptsDistinctKeys(t *testing.T) {
	set := BindingSet{
		{Keys: []string{"o"}, Description: "open"},
		{Keys: []string{"O"}, Description: "new workspace"},
	}
	if err := set.Validate(); err != nil {
		t.Errorf("Validate() = %v, want nil", err)
	}
}

// TestDisplayedPreservesDeclarationOrder guards against an implementation
// that happens to pass the two-item case above by accident (e.g. by sorting
// keys) but reorders a longer set.
func TestDisplayedPreservesDeclarationOrder(t *testing.T) {
	set := BindingSet{
		{Keys: []string{"5"}, Description: "fifth", DisplayOnScreen: true},
		{Keys: []string{"1"}, Description: "first", DisplayOnScreen: true},
		{Keys: []string{"z"}, Description: "hidden"},
		{Keys: []string{"3"}, Description: "third", DisplayOnScreen: true},
		{Keys: []string{"2"}, Description: "second", DisplayOnScreen: true},
	}
	got := set.Displayed()
	want := []string{"5", "1", "3", "2"}
	if len(got) != len(want) {
		t.Fatalf("got %d bindings, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		if got[i].Keys[0] != w {
			t.Errorf("Displayed()[%d].Keys[0] = %q, want %q (order changed)", i, got[i].Keys[0], w)
		}
	}
}

// TestDisplayedOnEmptySet guards the zero-value/no-bindings case: nothing to
// range over should return an empty, non-nil-panicking slice.
func TestDisplayedOnEmptySet(t *testing.T) {
	var set BindingSet
	got := set.Displayed()
	if len(got) != 0 {
		t.Errorf("got %d, want 0: %+v", len(got), got)
	}
}

// TestBindingSetValidatesEmptySet guards Validate on a set with nothing in
// it: no keys means nothing can collide, so it must report no error.
func TestBindingSetValidatesEmptySet(t *testing.T) {
	var set BindingSet
	if err := set.Validate(); err != nil {
		t.Errorf("Validate() on empty set = %v, want nil", err)
	}
}

// TestBindingSetAcceptsMultiKeyBinding covers a single binding declaring
// several keys (e.g. vim-style "j" and an arrow key both driving the same
// handler) — Validate must not treat a binding's own keys as colliding with
// each other, and MatchKey must recognize every one of them.
func TestBindingSetAcceptsMultiKeyBinding(t *testing.T) {
	set := BindingSet{
		{Keys: []string{"j", "Down", "n"}, Description: "next"},
	}
	if err := set.Validate(); err != nil {
		t.Errorf("Validate() = %v, want nil", err)
	}
	for _, k := range []string{"j", "Down", "n"} {
		if !MatchKey(set[0], k) {
			t.Errorf("MatchKey(%q) = false, want true", k)
		}
	}
}

// TestBindingSetRejectsPartialKeyOverlap covers two bindings that each
// declare several keys but share only one of them — the collision must still
// be caught even though most of the keys involved are distinct.
// TestGlobalKeysCoversQuit guards the two keys that must end the program
// from anywhere: q, and Ctrl+C (tcell disables terminal signal generation
// under raw mode, so Ctrl+C arrives as an ordinary key event rather than
// SIGINT and needs an explicit binding to do anything at all). It must also
// validate as any other scope does.
func TestGlobalKeysCoversQuit(t *testing.T) {
	if err := GlobalKeys.Validate(); err != nil {
		t.Errorf("GlobalKeys.Validate() = %v, want nil", err)
	}
	for _, k := range []string{"q", "Ctrl+C"} {
		found := false
		for _, b := range GlobalKeys {
			if MatchKey(b, k) {
				found = true
			}
		}
		if !found {
			t.Errorf("GlobalKeys has no binding for %q", k)
		}
	}
}

// TestGlobalKeysMatchesTcellsRealEventName is the test that would have
// caught the original bug: it builds a real *tcell.EventKey the exact way
// tcell's own scanner does for a Ctrl+C keypress — KeyCtrlC with ModCtrl
// set, which is how it always arrives, never with ModNone — and checks
// GlobalKeys against EventKey.Name() itself, not against a belief about
// what that name is. tcell's KeyNames table spells this key "Ctrl-C"
// (hyphen), but Name() rewrites it to "Ctrl+C" once ModCtrl is set; a
// binding declared with the table's raw spelling would validate cleanly and
// then silently never fire.
func TestGlobalKeysMatchesTcellsRealEventName(t *testing.T) {
	ev := tcell.NewEventKey(tcell.KeyCtrlC, 0, tcell.ModCtrl)
	name := ev.Name()
	found := false
	for _, b := range GlobalKeys {
		if MatchKey(b, name) {
			found = true
		}
	}
	if !found {
		t.Errorf("GlobalKeys has no binding matching a real Ctrl+C event's Name() = %q", name)
	}
}

// TestMatchKeyToleratesTheHyphenSpellingOfCtrlKeys covers the tolerance
// MatchKey now provides in both directions: tcell's own KeyNames table
// spells these "Ctrl-C", EventKey.Name() spells them "Ctrl+C" for a real
// keypress, and a binding or a lookup declared with either one must still
// match the other. Accepting both costs nothing and survives tcell changing
// its mind about which spelling is canonical.
func TestMatchKeyToleratesTheHyphenSpellingOfCtrlKeys(t *testing.T) {
	plus := Binding{Keys: []string{"Ctrl+C"}}
	if !MatchKey(plus, "Ctrl-C") {
		t.Error(`MatchKey({Keys: ["Ctrl+C"]}, "Ctrl-C") = false, want true`)
	}
	hyphen := Binding{Keys: []string{"Ctrl-C"}}
	if !MatchKey(hyphen, "Ctrl+C") {
		t.Error(`MatchKey({Keys: ["Ctrl-C"]}, "Ctrl+C") = false, want true`)
	}
}

// TestBindingSetRejectsSameKeyInDifferentCtrlSpellings guards Validate the
// same way: two bindings declaring what is really the same key, spelled
// differently, must still collide rather than validate as distinct and
// leave a runtime ambiguity behind.
func TestBindingSetRejectsSameKeyInDifferentCtrlSpellings(t *testing.T) {
	set := BindingSet{
		{Keys: []string{"Ctrl+C"}, Description: "quit"},
		{Keys: []string{"Ctrl-C"}, Description: "cancel"},
	}
	if err := set.Validate(); err == nil {
		t.Error("Ctrl+C and Ctrl-C are the same key and must be an error")
	}
}

// TestKeyNameHandlesPlainRuneKeys is the test that would have caught the
// gap MatchKey's own suite never exercised: every existing MatchKey test
// calls it with a literal string like "j", never with a real event. A
// plainly-typed "j" arrives as KeyRune with no entry in tcell's own
// KeyNames table, so EventKey.Name() alone returns "Rune[j]" — a Binding
// declared "j" (as every side panel's j/k movement is) would silently never
// fire against a real keypress. KeyName is what a caller must use instead.
func TestKeyNameHandlesPlainRuneKeys(t *testing.T) {
	for _, r := range []rune{'j', 'k', 'q', 's', 'a', '1', '4', '+', '_'} {
		ev := tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone)
		if got := KeyName(ev); got != string(r) {
			t.Errorf("KeyName(rune %q) = %q, want %q", r, got, string(r))
		}
	}
}

// TestKeyNameHandlesNamedKeys covers the keys that DO have a KeyNames table
// entry, where Name() already returns the right thing — KeyName must not
// change that.
func TestKeyNameHandlesNamedKeys(t *testing.T) {
	cases := []struct {
		key  tcell.Key
		mod  tcell.ModMask
		want string
	}{
		{tcell.KeyDown, tcell.ModNone, "Down"},
		{tcell.KeyUp, tcell.ModNone, "Up"},
		{tcell.KeyTab, tcell.ModNone, "Tab"},
		{tcell.KeyBacktab, tcell.ModNone, "Backtab"},
		{tcell.KeyCtrlC, tcell.ModCtrl, "Ctrl+C"},
	}
	for _, c := range cases {
		ev := tcell.NewEventKey(c.key, 0, c.mod)
		if got := KeyName(ev); got != c.want {
			t.Errorf("KeyName(%v) = %q, want %q", c.key, got, c.want)
		}
	}
}

// TestKeyNameMatchesBindingsForARealRuneEvent is the end-to-end version:
// a Binding declared "j" must actually match a constructed real keypress
// via KeyName, not merely via the bare string MatchKey's other tests use.
func TestKeyNameMatchesBindingsForARealRuneEvent(t *testing.T) {
	b := Binding{Keys: []string{"j", "Down"}}
	ev := tcell.NewEventKey(tcell.KeyRune, 'j', tcell.ModNone)
	if !MatchKey(b, KeyName(ev)) {
		t.Errorf("a real 'j' keypress should match a Binding declared with \"j\"")
	}
}

// TestKeyNameKeepsModifiersOnRuneKeys is the regression test for the fourth
// instance of this bug class: KeyName used to do string(ev.Rune()) for any
// KeyRune event regardless of modifiers, so a real "Alt+j" keypress
// collapsed to plain "j" — silently colliding with (and firing) whatever
// plain "j" was bound to, rather than matching a distinct "Alt+j" binding.
// Nothing binds Alt+ or Meta+ anything today, so this was not yet live, but
// it is exactly the shape of bug that already hit Ctrl-C (spelling) and
// Shift+Tab (rewritten to bare Backtab) once each.
//
// Cases use tcell.NewEventKey, the only public constructor — which does its
// own normalization before an event exists at all, so the cases below are
// not arbitrary: they're what NewEventKey actually produces, and each
// comment says why.
func TestKeyNameKeepsModifiersOnRuneKeys(t *testing.T) {
	cases := []struct {
		name string
		r    rune
		mod  tcell.ModMask
		want string
	}{
		{"Alt+letter stays a KeyRune with the modifier intact", 'j', tcell.ModAlt, "Alt+j"},
		// NewEventKey harmonizes a rune event carrying only ModShift back to
		// ModNone ("Windows reports ModShift for shifted keys... let's
		// harmonize this") — the rune itself already reflects a real shift
		// (Shift+j produces the rune 'J', not 'j' plus a flag), so a
		// standalone Shift+<rune> is not constructible at all, and "j" here
		// is correct, not a gap.
		{"bare Shift collapses to no modifier, by tcell's own design", 'j', tcell.ModShift, "j"},
		// Ctrl+<letter> alone is special-cased inside NewEventKey itself: it
		// rewrites Key() to a distinct KeyCtrlA..KeyCtrlZ constant rather
		// than leaving it as KeyRune, so it never reaches KeyName's KeyRune
		// branch at all — see TestKeyNameHandlesNamedKeys's Ctrl+C case for
		// that path. A digit is untouched by that rewrite (it only matches
		// 'a'-'z'/'A'-'Z'), so Ctrl+1 is the realistic case for this
		// function's own rune-modifier branch.
		{"Ctrl+digit stays a KeyRune (letters are rewritten to KeyCtrlX)", '1', tcell.ModCtrl, "Ctrl+1"},
		{"two modifiers on a letter are not rewritten either way", 'j', tcell.ModAlt | tcell.ModCtrl, "Alt+Ctrl+j"},
		{"no modifier", 'j', tcell.ModNone, "j"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ev := tcell.NewEventKey(tcell.KeyRune, c.r, c.mod)
			if got := KeyName(ev); got != c.want {
				t.Errorf("KeyName(rune %q, mod %v) = %q, want %q", c.r, c.mod, got, c.want)
			}
		})
	}
}

// TestCanonicalKeyNormalizesModifierOrder covers the "next hole" this bug
// class predicts: a Binding declaring two or more modifiers in a different
// order than KeyName ever actually produces must still match, the same way
// "Ctrl-C" and "Ctrl+C" already do.
func TestCanonicalKeyNormalizesModifierOrder(t *testing.T) {
	if canonicalKey("Ctrl+Alt+x") != canonicalKey("Alt+Ctrl+x") {
		t.Errorf("canonicalKey(%q) = %q, canonicalKey(%q) = %q, want equal",
			"Ctrl+Alt+x", canonicalKey("Ctrl+Alt+x"), "Alt+Ctrl+x", canonicalKey("Alt+Ctrl+x"))
	}

	b := Binding{Keys: []string{"Ctrl+Alt+x"}}
	ev := tcell.NewEventKey(tcell.KeyRune, 'x', tcell.ModAlt|tcell.ModCtrl)
	if !MatchKey(b, KeyName(ev)) {
		t.Errorf("a Binding declared %q should match a real Alt+Ctrl+x keypress declared in the other order", "Ctrl+Alt+x")
	}
}

// TestCanonicalKeyLeavesThePlusKeyAlone guards the edge case
// canonicalKey's modifier-reordering must not mangle: the literal "+" key
// this board already binds (screen-mode cycling) splits into two empty
// strings around its own "+", which is not a modifier+key combination.
func TestCanonicalKeyLeavesThePlusKeyAlone(t *testing.T) {
	if got := canonicalKey("+"); got != "+" {
		t.Errorf(`canonicalKey("+") = %q, want "+" unchanged`, got)
	}
	ev := tcell.NewEventKey(tcell.KeyRune, '+', tcell.ModNone)
	if got := KeyName(ev); got != "+" {
		t.Errorf(`KeyName(rune '+') = %q, want "+"`, got)
	}
}

func TestBindingSetRejectsPartialKeyOverlap(t *testing.T) {
	set := BindingSet{
		{Keys: []string{"j", "Down"}, Description: "next"},
		{Keys: []string{"Down", "PgDn"}, Description: "page down"},
	}
	if err := set.Validate(); err == nil {
		t.Error("two bindings sharing only 'Down' must be an error")
	}
}

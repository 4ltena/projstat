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

func TestBindingSetRejectsPartialKeyOverlap(t *testing.T) {
	set := BindingSet{
		{Keys: []string{"j", "Down"}, Description: "next"},
		{Keys: []string{"Down", "PgDn"}, Description: "page down"},
	}
	if err := set.Validate(); err == nil {
		t.Error("two bindings sharing only 'Down' must be an error")
	}
}

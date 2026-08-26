package tui

import (
	"strings"
	"testing"

	"github.com/4ltena/projstat/internal/tui/render"
)

func bindings(descs ...string) BindingSet {
	out := make(BindingSet, 0, len(descs))
	for i, d := range descs {
		out = append(out, Binding{
			Keys: []string{string(rune('a' + i))}, Description: d, DisplayOnScreen: true,
		})
	}
	return out
}

func TestStatusBarFitsExactly(t *testing.T) {
	local := bindings("open in cmux", "new workspace", "resume session")
	global := bindings("keybindings", "quit")
	for _, w := range []int{40, 60, 80, 120} {
		got := StatusBar(local, global, w)
		if render.Width(got) != w {
			t.Errorf("w=%d: width = %d: %q", w, render.Width(got), got)
		}
	}
}

func TestStatusBarDropsFieldsFromTheRightWhenNarrow(t *testing.T) {
	local := bindings("open in cmux", "new workspace", "resume session")
	global := bindings("keybindings")

	wide := StatusBar(local, global, 120)
	narrow := StatusBar(local, global, 34)

	if !strings.Contains(wide, "resume session") {
		t.Error("a wide bar should show every local binding")
	}
	if strings.Contains(narrow, "resume session") {
		t.Error("a narrow bar should drop the rightmost local bindings")
	}
	if !strings.Contains(narrow, "open in cmux") {
		t.Error("the leftmost binding is the last to go")
	}
}

func TestStatusBarAlwaysKeepsTheKeybindingsEscape(t *testing.T) {
	local := bindings("a very long description indeed", "another long one")
	global := BindingSet{{Keys: []string{"?"}, Description: "keys", DisplayOnScreen: true}}

	got := StatusBar(local, global, 20)
	if !strings.Contains(got, "?") {
		t.Errorf("the ? escape must survive any width, got %q", got)
	}
}

func TestStatusBarOnAnEmptyScopeStillFills(t *testing.T) {
	if got := StatusBar(nil, nil, 30); render.Width(got) != 30 {
		t.Errorf("width = %d, want 30: %q", render.Width(got), got)
	}
}

// TestStatusBarDropsAFieldThatAloneExceedsTheWidth covers a single binding
// whose description alone is wider than the bar. The algorithm only ever
// drops whole fields, never truncates mid-field, so the field must vanish
// entirely rather than appear cut off.
func TestStatusBarDropsAFieldThatAloneExceedsTheWidth(t *testing.T) {
	local := bindings("a description far too long to ever fit in this narrow width")
	got := StatusBar(local, nil, 10)
	if render.Width(got) != 10 {
		t.Errorf("width = %d, want 10: %q", render.Width(got), got)
	}
	if strings.Contains(got, "description") {
		t.Errorf("a field wider than the whole bar must be dropped, not truncated mid-field: %q", got)
	}
}

// TestStatusBarWithLocalBindingsButNoGlobals covers a scope with local
// bindings but nothing global at all (no escape hatch to preserve).
func TestStatusBarWithLocalBindingsButNoGlobals(t *testing.T) {
	local := bindings("open in cmux", "new workspace")
	got := StatusBar(local, nil, 80)
	if render.Width(got) != 80 {
		t.Errorf("width = %d, want 80: %q", render.Width(got), got)
	}
	if !strings.Contains(got, "open in cmux") || !strings.Contains(got, "new workspace") {
		t.Errorf("both local bindings should appear with no globals present: %q", got)
	}
}

// TestStatusBarWithGlobalsButNoLocalBindings is the reverse: a scope with
// nothing local, only globals. Only the last global (the escape hatch) is
// ever rendered — the others do not additionally appear even when there is
// room, matching StatusBar's contract of preserving exactly one guaranteed
// key.
func TestStatusBarWithGlobalsButNoLocalBindings(t *testing.T) {
	global := bindings("keybindings", "quit")
	got := StatusBar(nil, global, 80)
	if render.Width(got) != 80 {
		t.Errorf("width = %d, want 80: %q", render.Width(got), got)
	}
	if !strings.Contains(got, "quit") {
		t.Errorf("the last global binding should appear with no locals present: %q", got)
	}
	if strings.Contains(got, "keybindings") {
		t.Errorf("only the last global binding is the guaranteed escape hatch, got %q", got)
	}
}

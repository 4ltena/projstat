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
// nothing local, only globals. At a width with room to spare, every global
// appears — only the *last* global is specially protected (see
// TestStatusBarEscapeHatchDegradesToItsBareKeyBeforeVanishing), not the only
// one shown.
func TestStatusBarWithGlobalsButNoLocalBindings(t *testing.T) {
	global := bindings("keybindings", "quit")
	got := StatusBar(nil, global, 80)
	if render.Width(got) != 80 {
		t.Errorf("width = %d, want 80: %q", render.Width(got), got)
	}
	if !strings.Contains(got, "keybindings") || !strings.Contains(got, "quit") {
		t.Errorf("both globals should appear with no locals present and room to spare: %q", got)
	}
}

// TestStatusBarShowsAllGlobalsWhenTheyFit is the case that was missing
// before: two globals at a width where both comfortably fit, alongside a
// local binding too. Regression guard for the bug where only the final
// global was ever rendered, at any width.
func TestStatusBarShowsAllGlobalsWhenTheyFit(t *testing.T) {
	local := bindings("open in cmux")
	global := bindings("keybindings", "quit")
	got := StatusBar(local, global, 80)
	if render.Width(got) != 80 {
		t.Errorf("width = %d, want 80: %q", render.Width(got), got)
	}
	for _, want := range []string{"open in cmux", "keybindings", "quit"} {
		if !strings.Contains(got, want) {
			t.Errorf("got %q, want it to contain %q", got, want)
		}
	}
}

// TestStatusBarDropsLocalsBeforeAnyNonFinalGlobal covers the two-tier drop
// order: at a width wide enough for both globals plus the tail but too
// narrow to also keep the local binding, the local must go first even
// though it's positioned before the globals on the line.
func TestStatusBarDropsLocalsBeforeAnyNonFinalGlobal(t *testing.T) {
	local := bindings("open in cmux")
	global := bindings("keybindings", "quit")
	got := StatusBar(local, global, 25)
	if render.Width(got) != 25 {
		t.Errorf("width = %d, want 25: %q", render.Width(got), got)
	}
	if strings.Contains(got, "open in cmux") {
		t.Errorf("a local binding must drop before any non-final global does: %q", got)
	}
	if !strings.Contains(got, "keybindings") || !strings.Contains(got, "quit") {
		t.Errorf("both globals should survive once the local binding is gone: %q", got)
	}
}

// TestStatusBarEscapeHatchDegradesToItsBareKeyBeforeVanishing covers the
// promise that the final global survives any width: below the width its full
// "key:description" field needs, it must degrade to its bare key (one
// column) rather than disappear.
func TestStatusBarEscapeHatchDegradesToItsBareKeyBeforeVanishing(t *testing.T) {
	global := BindingSet{{Keys: []string{"?"}, Description: "keys", DisplayOnScreen: true}}
	fullWidth := render.Width(" ?:keys") // leading space + the full field

	for _, w := range []int{1, 2, 3} {
		got := StatusBar(nil, global, w)
		if render.Width(got) != w {
			t.Errorf("w=%d: width = %d: %q", w, render.Width(got), got)
		}
		if !strings.Contains(got, "?") {
			t.Errorf("w=%d: the ? key itself must survive, got %q", w, got)
		}
	}

	// Exactly wide enough for the full field: it must appear whole.
	atFull := StatusBar(nil, global, fullWidth)
	if !strings.Contains(atFull, "?:keys") {
		t.Errorf("w=%d (exactly the full field's width): want the full field, got %q", fullWidth, atFull)
	}

	// One column short: the full field no longer fits, so it must degrade to
	// the bare key rather than disappear or get sliced mid-field.
	atShort := StatusBar(nil, global, fullWidth-1)
	if strings.Contains(atShort, "keys") {
		t.Errorf("w=%d: the full field should no longer fit, got %q", fullWidth-1, atShort)
	}
	if !strings.Contains(atShort, "?") {
		t.Errorf("w=%d: the bare key must still appear, got %q", fullWidth-1, atShort)
	}
}

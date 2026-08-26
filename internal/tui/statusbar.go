package tui

import (
	"strings"

	"github.com/4ltena/projstat/internal/tui/render"
)

// StatusBar renders the bottom line for the focused scope.
//
// The whole line is rebuilt per focus rather than kept as one fixed hint row:
// a bar that does not change with focus teaches the wrong keys.
//
// When the line does not fit, local bindings are dropped from the right. The
// global escape hatch (the last global binding, conventionally ?) is never
// dropped: losing the key that lists every other key is the one truncation a
// user cannot recover from.
func StatusBar(local, global BindingSet, w int) string {
	if w <= 0 {
		return ""
	}
	globals := global.Displayed()
	tail := ""
	if len(globals) > 0 {
		tail = field(globals[len(globals)-1])
	}

	locals := local.Displayed()
	for n := len(locals); n >= 0; n-- {
		parts := make([]string, 0, n+1)
		for _, b := range locals[:n] {
			parts = append(parts, field(b))
		}
		if tail != "" {
			parts = append(parts, tail)
		}
		line := " " + strings.Join(parts, "  ")
		if render.Width(line) <= w {
			return render.Pad(line, w)
		}
	}
	return render.Pad(" "+tail, w)
}

// field is "key:description", the form lazygit uses on its bottom bar.
func field(b Binding) string {
	if len(b.Keys) == 0 {
		return b.Description
	}
	return b.Keys[0] + ":" + b.Description
}

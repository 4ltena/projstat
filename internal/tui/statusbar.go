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
// Fields are one list, locals followed by globals in declaration order, and
// are dropped from the right when the line does not fit: every local binding
// goes first, right to left, down to none; only once none remain do
// non-final global bindings also start dropping, right to left. The final
// global binding (conventionally ?) is the escape hatch and is the one field
// StatusBar guarantees at any width: rather than disappearing when its full
// "key:description" field no longer fits, it degrades to its bare key (a
// single column). Losing the key that lists every other key is the one
// truncation a user cannot recover from.
//
// That guarantee is projstat's own choice, not inherited practice: real
// lazygit drops its bottom-bar fields strictly right to left with nothing
// protected, and its own ? entry is among the first things to go under a
// narrow terminal. This board is far less familiar than lazygit's own
// interface, so the tradeoff is made deliberately here rather than by
// precedent.
func StatusBar(local, global BindingSet, w int) string {
	if w <= 0 {
		return ""
	}
	locals := local.Displayed()
	globals := global.Displayed()

	var tail Binding
	hasTail := len(globals) > 0
	nonFinal := globals
	if hasTail {
		tail = globals[len(globals)-1]
		nonFinal = globals[:len(globals)-1]
	}

	// Two-tier drop: locals go first, right to left, down to none; only
	// once none remain do non-final globals also start dropping, right to
	// left. The final global (tail) is never a candidate here — it is
	// appended to every combination tried below.
	for nLocal := len(locals); nLocal >= 0; nLocal-- {
		minGlobal := 0
		if nLocal > 0 {
			minGlobal = len(nonFinal) // locals not yet exhausted: keep every non-final global
		}
		for nGlobal := len(nonFinal); nGlobal >= minGlobal; nGlobal-- {
			if line, ok := statusBarLine(locals[:nLocal], nonFinal[:nGlobal], tail, hasTail, w); ok {
				return line
			}
		}
	}

	// Every droppable field is gone and even the tail's full field doesn't
	// fit: fall back to its bare key alone, without the leading space, so a
	// single column is enough for it to survive. Only below that width does
	// render.Pad's ellipsis take over, which is the one point past which
	// even the bare key itself cannot be shown honestly.
	if hasTail {
		key := bareKey(tail)
		if render.Width(key) <= w {
			return render.Pad(key, w)
		}
	}
	return render.Pad("", w)
}

// statusBarLine renders one candidate combination of fields, returning
// ok=false when it doesn't fit w.
func statusBarLine(locals, nonFinal []Binding, tail Binding, hasTail bool, w int) (string, bool) {
	parts := make([]string, 0, len(locals)+len(nonFinal)+1)
	for _, b := range locals {
		parts = append(parts, field(b))
	}
	for _, b := range nonFinal {
		parts = append(parts, field(b))
	}
	if hasTail {
		parts = append(parts, field(tail))
	}
	line := " " + strings.Join(parts, "  ")
	if render.Width(line) <= w {
		return render.Pad(line, w), true
	}
	return "", false
}

// field is "key:description", the form lazygit uses on its bottom bar.
func field(b Binding) string {
	if len(b.Keys) == 0 {
		return b.Description
	}
	return b.Keys[0] + ":" + b.Description
}

// withRightTag overlays a short status tag — Feed.Source(), "local" or
// "server" — onto the right end of an already width-w footer line, in
// whatever trailing padding that line has to spare.
//
// It never grows the line past w and never steals a column real content is
// using: content is measured after trimming trailing spaces (the padding
// every branch of footerLine already fills with — Pad always pads with
// plain ASCII spaces, never anything wider), and if the tag plus its one
// leading space does not fit in what remains, the line comes back
// unchanged rather than truncating or corrupting something that already
// earned its place there. A terminal too narrow for the tag simply does not
// show one — the same graceful degradation StatusBar's own field-dropping
// already practices for everything else on this row.
func withRightTag(line, tag string, w int) string {
	if tag == "" || w <= 0 {
		return line
	}
	content := strings.TrimRight(line, " ")
	avail := w - render.Width(content)
	field := " " + tag
	if render.Width(field) > avail {
		return line
	}
	return content + strings.Repeat(" ", avail-render.Width(field)) + field
}

// bareKey is a binding's first key alone, with no description — the last
// fallback for the escape hatch when even its full field doesn't fit.
func bareKey(b Binding) string {
	if len(b.Keys) == 0 {
		return b.Description
	}
	return b.Keys[0]
}

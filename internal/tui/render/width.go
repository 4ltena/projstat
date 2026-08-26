package render

import (
	"strings"

	"github.com/rivo/uniseg"
)

// Width counts terminal columns, not runes and not bytes.
//
// The board's own text is English, but a card shows the project's own
// current-state document, which is Japanese. Counting those runes as one
// column each shifts every column to their right.
//
// uniseg is already compiled in via tview's tcell, so this costs no additional
// module. It counts grapheme clusters rather than runes, which is also what
// makes an emoji sequence measure as one cell instead of several.
func Width(s string) int { return uniseg.StringWidth(s) }

// Pad fits s into exactly w columns, padding with spaces or truncating with an
// ellipsis.
//
// Truncation never splits a full-width rune. Emitting half of one corrupts the
// rest of the line, which is worse than losing the character.
func Pad(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if n := Width(s); n == w {
		return s
	} else if n < w {
		return s + strings.Repeat(" ", w-n)
	}
	return truncate(s, w)
}

// truncate cuts s to at most w columns, appending an ellipsis when there is
// room for one.
func truncate(s string, w int) string {
	if w == 1 {
		// No room for content plus a marker; a bare ellipsis says "there was
		// something here" more usefully than an arbitrary first character.
		return "…"
	}
	limit := w - 1 // reserve one column for the ellipsis
	var b strings.Builder
	used := 0
	rest := s
	for rest != "" {
		// Advance a grapheme cluster at a time, not a rune at a time: a
		// combining sequence must not be split, and its width is the
		// cluster's, not the sum of its runes'.
		cluster, remainder, width, _ := uniseg.FirstGraphemeClusterInString(rest, -1)
		if used+width > limit {
			break
		}
		b.WriteString(cluster)
		used += width
		rest = remainder
	}
	out := b.String() + "…"
	// A dropped 2-wide rune can leave us a column short; pad it back.
	if n := Width(out); n < w {
		out += strings.Repeat(" ", w-n)
	}
	return out
}

// TruncatePath shortens a path from the left, keeping the leaf.
//
// school/internships/jigjig/sabera-presentation-copilot truncated from the
// front is unidentifiable; truncated from the back it still reads.
func TruncatePath(path string, max int) string {
	if Width(path) <= max {
		return path
	}
	segments := strings.Split(path, "/")
	leaf := segments[len(segments)-1]

	if Width(leaf) > max {
		// Even the leaf alone doesn't fit: there is no column left for the
		// "…/" marker on top of it, so drop path context entirely and
		// truncate the leaf by itself. This is the only branch that may
		// legitimately corrupt the leaf's own trailing character.
		return truncate(leaf, max)
	}

	out := leaf
	for i := len(segments) - 2; i >= 0; i-- {
		candidate := segments[i] + "/" + out
		if Width("…/"+candidate) > max {
			break
		}
		out = candidate
	}
	if out == path {
		// Nothing was dropped — every segment made it back in.
		return path
	}
	if Width("…/"+out) > max {
		// The leaf fits on its own, but there is no room left to also mark
		// that segments ahead of it were dropped. Show it bare: the leaf
		// did not need truncating, and forcing an ellipsis onto it just to
		// signal "there was more" would corrupt text that already fit.
		return out
	}
	return "…/" + out
}

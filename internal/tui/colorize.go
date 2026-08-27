package tui

import (
	"fmt"

	"github.com/rivo/tview"

	"github.com/4ltena/projstat/internal/health"
	"github.com/4ltena/projstat/internal/session"
)

// selectionFG/selectionBG are the "this panel's own cursor is here" bar —
// lazygit-style: a solid color block, not a per-field tint, so it reads
// unambiguously against whatever color the row's own mark glyph carries.
const (
	selectionFG = "white"
	selectionBG = "blue"
)

// colorizeRows turns the plain, already-width-padded lines a render.XList
// function returns into tview markup: the row at cursor gets a solid
// selection bar (selectionFG on selectionBG, overriding any mark color so
// the highlight always reads clearly against every possible mark color),
// and every other row's leading single-byte mark glyph — see this file's
// own package doc comment on why that assumption is safe — gets colored by
// markColor(i), the semantic color for that row ("" means "no color, plain
// text").
//
// Every line, selected or not, is escaped via tview.Escape first: this
// package renders real project data (paths, categories, next-action text
// pulled from real documents) that can contain a literal "[", which
// tview's dynamic-color parser would otherwise misread as the start of a
// tag. Escaping happens on the already-padded plain line, before any tag
// is added, so it changes what a "[" displays as, never how many columns
// the line occupies — the padding math in internal/tui/render, which this
// function never touches, stays authoritative.
//
// This is the only place in this package that adds color tags. It is
// deliberately not in internal/tui/render: that package has no tview
// import and stays the source projstat health's plain-text and JSON
// output also uses — see this task's own brief for why that boundary
// matters.
func colorizeRows(lines []string, cursor int, markColor func(i int) string) []string {
	out := make([]string, len(lines))
	for i, line := range lines {
		if i == cursor {
			out[i] = fmt.Sprintf("[%s:%s]%s[-:-:-]", selectionFG, selectionBG, tview.Escape(line))
			continue
		}
		color := markColor(i)
		if color == "" || len(line) < 1 {
			out[i] = tview.Escape(line)
			continue
		}
		mark, rest := line[:1], line[1:]
		out[i] = fmt.Sprintf("[%s:-]%s[-:-:-]%s", color, tview.Escape(mark), tview.Escape(rest))
	}
	return out
}

func healthColor(l health.Level) string {
	switch l {
	case health.OffTrack:
		return "red"
	case health.AtRisk:
		return "yellow"
	case health.OnTrack:
		return "green"
	case health.Dormant:
		return "gray"
	default: // health.Unknown
		return ""
	}
}

func sessionMarkColor(s session.Status) string {
	switch s {
	case session.Blocked, session.Failed:
		return "red"
	case session.Waiting:
		return "yellow"
	case session.Running:
		return "green"
	case session.Idle:
		return "gray"
	default:
		return ""
	}
}

// taskMarkColor maps model.Task.State to the semantic color for its glyph.
// render.taskMark (internal/tui/render/render.go) is unexported and switches
// on the same "complete"/"in-progress" string values, so this duplicates its
// case labels rather than calling it — that's acceptable here (mapping the
// same classifier values to a different output, color instead of glyph, not
// duplicating the actual rule) since neither internal/model nor
// internal/scan exports named constants for these state strings to depend
// on instead (confirmed by search: every state string in this codebase,
// including render.taskMark's own switch, is a plain literal).
func taskMarkColor(state string) string {
	switch state {
	case "complete":
		return "green"
	case "in-progress":
		return "yellow"
	default: // an unstarted/unknown task — no color, matches taskMark's own default of " "
		return ""
	}
}

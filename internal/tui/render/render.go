// Package render turns a snapshot into lines of text.
//
// Nothing here imports tview. Rendering is a pure function of data and a
// column count, which is what lets the board be tested without a terminal.
package render

import (
	"fmt"
	"path"
	"strings"

	"github.com/4ltena/projstat/internal/health"
	"github.com/4ltena/projstat/internal/model"
	"github.com/4ltena/projstat/internal/session"
	"github.com/4ltena/projstat/internal/tui/state"
)

// ProjectList renders one line per row, each exactly w columns wide.
//
// The layout gives the path whatever the fixed columns do not take, because
// the path is the only field a reader uses to identify a row.
func ProjectList(rows []state.Row, w int) []string {
	const (
		markCol  = 1
		stageCol = 8 // "5 Review"
		gap      = 1
	)
	pathCol := w - markCol - gap - stageCol - gap
	if pathCol < 8 {
		// Too narrow for the stage column; drop it rather than the path.
		pathCol = w - markCol - gap
	}

	out := make([]string, 0, len(rows))
	for _, r := range rows {
		var b strings.Builder
		b.WriteString(HealthMark(r.Health.Level))
		b.WriteString(" ")
		b.WriteString(Pad(TruncatePath(r.Path, pathCol), pathCol))
		if pathCol != w-markCol-gap {
			b.WriteString(" ")
			b.WriteString(Pad(stageText(r), stageCol))
		}
		out = append(out, Pad(b.String(), w))
	}
	return out
}

func stageText(r state.Row) string {
	if r.Unregistered {
		return "unreg"
	}
	return SubStageLabel(r.SubStage)
}

// SessionList renders one line per session, each exactly w columns wide.
//
// A Session carries no project name of its own — resolving CWD back onto a
// registered project's name is internal/config.ResolveProject's job, and
// this package has no reason to depend on it — so the leaf of CWD stands in
// for the project name, the same "keep what identifies it" rule TruncatePath
// already applies to a full path.
func SessionList(sessions []session.Session, now int64, w int) []string {
	out := make([]string, 0, len(sessions))
	for _, s := range sessions {
		var b strings.Builder
		b.WriteString(sessionMark(s.Status))
		b.WriteString(" ")
		b.WriteString(path.Base(s.CWD))
		if s.BlockedOn != "" {
			b.WriteString(" ")
			b.WriteString(s.BlockedOn)
		}
		b.WriteString(" ")
		b.WriteString(elapsedSince(now, s.Since))
		out = append(out, Pad(b.String(), w))
	}
	return out
}

// sessionMark is a single column standing in for a session's urgency, on the
// same session.Urgency ranking the session package itself sorts by.
func sessionMark(s session.Status) string {
	switch s {
	case session.Blocked:
		return "!"
	case session.Failed:
		return "x"
	case session.Waiting:
		return "-"
	case session.Running:
		return ">"
	case session.Idle:
		return "."
	default:
		return "?"
	}
}

// elapsedSince renders now-since as a compact age: seconds, minutes, hours,
// or days, whichever keeps the number small. A session list has no room for
// "2h13m20s", and a reader checking what is stale only needs the rough
// magnitude.
func elapsedSince(now, since int64) string {
	d := now - since
	if d < 0 {
		d = 0
	}
	switch {
	case d < 60:
		return fmt.Sprintf("%ds", d)
	case d < 3600:
		return fmt.Sprintf("%dm", d/60)
	case d < 86400:
		return fmt.Sprintf("%dh", d/3600)
	default:
		return fmt.Sprintf("%dd", d/86400)
	}
}

// TaskList renders one line per task, each exactly w columns wide.
func TaskList(tasks []model.Task, w int) []string {
	out := make([]string, 0, len(tasks))
	for _, t := range tasks {
		line := fmt.Sprintf("%s %-3d %s", taskMark(t.State), t.Number, t.Title)
		out = append(out, Pad(line, w))
	}
	return out
}

// Detail renders the main panel for one row.
func Detail(r state.Row, w int) []string {
	var out []string
	add := func(format string, args ...any) {
		out = append(out, Pad(fmt.Sprintf(format, args...), w))
	}

	add("%s", r.Path)
	if r.Unregistered {
		add("not in projects.toml")
		return out
	}

	add("%s · %s", SubStageLabel(r.SubStage), gitLine(r))
	add("")

	add("health: %s", healthWord(r.Health.Level))
	for _, reason := range r.Health.Reasons {
		add("  %s", reason)
	}
	add("")

	if len(r.Signals.Doc.NextAction) > 0 {
		add("next (%s)", r.Signals.Doc.Source)
		out = append(out, nextActionRows(r.Signals.Doc.NextAction, w)...)
		add("")
	}

	if r.Signals.TasksTotal > 0 || len(r.Signals.Tasks) > 0 {
		add("tasks %d/%d", r.Signals.TasksComplete, r.Signals.TasksTotal)
		for _, task := range r.Signals.Tasks {
			add("  %s %-3d %s", taskMark(task.State), task.Number, task.Title)
		}
		if r.Signals.TasksTruncated {
			add("  … more rows not shown")
		}
	}
	return out
}

func gitLine(r state.Row) string {
	if !r.Signals.IsGitRepo {
		return "no git history"
	}
	parts := []string{r.Signals.Branch, fmt.Sprintf("%dc", r.Signals.CommitCount)}
	if r.Signals.Dirty {
		parts = append(parts, "dirty")
	}
	if !r.Signals.HasUpstream {
		parts = append(parts, "no upstream")
	} else if r.Signals.Ahead > 0 {
		parts = append(parts, fmt.Sprintf("+%d unpushed", r.Signals.Ahead))
	}
	return strings.Join(parts, " · ")
}

func healthWord(l health.Level) string { return l.String() }

func taskMark(state string) string {
	switch state {
	case "complete":
		return "x"
	case "in-progress":
		return ">"
	default:
		return " "
	}
}

// MaxNextActionRows bounds the next-action block AFTER wrapping.
//
// The data layer's MaxNextActionLines caps source lines, which is not a cap on
// display size: measured on the real corpus, one line reaches 415 characters
// and 29 of 217 exceed 100. At 80 columns three such lines become eighteen
// rows and the detail pane is nothing else. The document keeps its full text —
// the same value is served as JSON to the web dashboard — so the bound belongs
// here.
const MaxNextActionRows = 6

// nextActionRows wraps the next-action lines and stops at MaxNextActionRows,
// marking the cut so the reader knows the document says more.
func nextActionRows(lines []string, w int) []string {
	var out []string
	for _, line := range lines {
		for _, row := range wrap("  "+line, w) {
			if len(out) == MaxNextActionRows-1 {
				return append(out, Pad("  … more in the document", w))
			}
			out = append(out, row)
		}
	}
	return out
}

// wrap breaks a line at column boundaries, counting full-width runes as two.
func wrap(s string, w int) []string {
	if Width(s) <= w {
		return []string{Pad(s, w)}
	}
	var out []string
	var b strings.Builder
	used := 0
	for _, r := range s {
		rw := Width(string(r))
		if used+rw > w {
			out = append(out, Pad(b.String(), w))
			b.Reset()
			used = 0
		}
		b.WriteRune(r)
		used += rw
	}
	if b.Len() > 0 {
		out = append(out, Pad(b.String(), w))
	}
	return out
}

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
	"github.com/rivo/uniseg"
)

// ProjectList renders one line per row, each exactly w columns wide.
//
// The layout gives the name whatever the fixed columns do not take. It
// shows path.Base(r.Path) — the project's own folder name — rather than
// the full path: a category prefix like "tools/" reads as noise at a
// glance across a list of ~87 projects the user already knows by folder
// name. r.Path itself, not this display string, stays the identifying
// field everywhere else in this package (annotation storage, cursor
// restoration, cmux resolution) — same split SessionList already makes
// between s.CWD (identity) and path.Base(s.CWD) (what it shows).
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
		b.WriteString(Pad(TruncatePath(path.Base(r.Path), pathCol), pathCol))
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
// Columns are a fixed budget, the same discipline ProjectList uses: the mark
// and the age never yield, because they're what makes the panel scannable at
// a glance without reading anything. BlockedOn goes next — it's why a
// session is stuck, which is the entire reason a panel this narrow earns its
// space. The project name is what gives: it's rendered last and absorbs
// whatever's left, truncating with a marker when it must. The real corpus
// has leaves at 27 and 31+ columns against a 24-column side panel, so it
// always must.
//
// A Session carries no project name of its own — resolving CWD back onto a
// registered project's name is internal/config.ResolveProject's job, and
// this package has no reason to depend on it — so the leaf of CWD stands in
// for the project name, the same "keep what identifies it" rule TruncatePath
// already applies to a full path.
func SessionList(sessions []session.Session, now int64, w int) []string {
	const (
		markCol      = 1
		ageCol       = 4 // "999d" and friends.
		blockedOnCol = 8
		gap          = 1
	)
	// mark, name, blockedOn, age — the order the caller-facing contract
	// specifies. Name's column is whatever the protected fields don't take;
	// below a width where that would leave less room than a truncated name
	// is worth reading, blockedOn is dropped whole — the same "drop a whole
	// column rather than shrink the identifying one" call ProjectList makes
	// for its stage column.
	nameCol := w - markCol - 3*gap - blockedOnCol - ageCol
	dropBlockedOn := nameCol < 6
	if dropBlockedOn {
		nameCol = w - markCol - 2*gap - ageCol
	}

	// Two sessions in the same project render identically otherwise — this
	// user runs Claude and Codex side by side, and Engine doesn't exist on
	// session.Session (it does not exist anywhere on this branch). SID does,
	// and is always unique, so it's the cheap disambiguator: only sessions
	// that actually collide pay for it, and only with a few characters.
	nameOf := make([]string, len(sessions))
	counts := map[string]int{}
	for i, s := range sessions {
		nameOf[i] = path.Base(s.CWD)
		counts[nameOf[i]]++
	}

	out := make([]string, 0, len(sessions))
	for i, s := range sessions {
		name := nameOf[i]
		nc := nameCol
		if counts[name] > 1 {
			// The disambiguating tag must survive truncation, so it's kept
			// out of TruncatePath's reach and appended after: truncating
			// name+tag as one string would let a long leaf push the tag off
			// the end, which defeats the point at exactly the width this
			// exists for.
			tag := " " + shortSID(s.SID)
			nc = nameCol - Width(tag)
			if nc < 1 {
				nc = 1
			}
			name = TruncatePath(name, nc) + tag
		}
		var b strings.Builder
		b.WriteString(sessionMark(s.Status))
		b.WriteString(" ")
		b.WriteString(Pad(name, nameCol))
		if !dropBlockedOn {
			b.WriteString(" ")
			b.WriteString(Pad(s.BlockedOn, blockedOnCol))
		}
		b.WriteString(" ")
		b.WriteString(Pad(elapsedSince(now, s.Since), ageCol))
		out = append(out, Pad(b.String(), w))
	}
	return out
}

// shortSID returns a few trailing characters of a session id — enough to
// tell two sessions in the same project apart, not to identify one on its
// own.
func shortSID(sid string) string {
	if len(sid) <= 4 {
		return sid
	}
	return sid[len(sid)-4:]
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
		if r.Signals.TasksCountsAreReal() {
			add("tasks %d/%d", r.Signals.TasksComplete, r.Signals.TasksTotal)
		} else {
			// A plan-sourced row's TasksTotal/TasksComplete are always 0 —
			// not a real "0 of 0" ratio, just this source never counting
			// completion (see model.Signals.TasksCountsAreReal). Printing
			// the ratio line here would show that 0/0 above real rows.
			add("tasks (from latest plan)")
		}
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

// wrap breaks a line at column boundaries, advancing a grapheme cluster at a
// time rather than a rune at a time — the same reason truncate() does, and
// for the same class of bug: a ZWJ family emoji sums to 4x its actual
// on-screen width if its four code points are measured individually instead
// of as the one cluster they render as (a flag emoji's regional-indicator
// pair sums to 2x). Measuring per rune doesn't currently visibly split a
// cluster across rows — the overcounting happens to push whole clusters to
// the next row instead — but it wraps well before it needs to, and it is one
// edit away from actually splitting one.
func wrap(s string, w int) []string {
	if Width(s) <= w {
		return []string{Pad(s, w)}
	}
	var out []string
	var b strings.Builder
	used := 0
	rest := s
	for rest != "" {
		cluster, remainder, width, _ := uniseg.FirstGraphemeClusterInString(rest, -1)
		if used+width > w {
			out = append(out, Pad(b.String(), w))
			b.Reset()
			used = 0
		}
		b.WriteString(cluster)
		used += width
		rest = remainder
	}
	if b.Len() > 0 {
		out = append(out, Pad(b.String(), w))
	}
	return out
}

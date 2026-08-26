package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"time"

	"github.com/4ltena/projstat/internal/board"
	"github.com/4ltena/projstat/internal/classify"
	"github.com/4ltena/projstat/internal/config"
	"github.com/4ltena/projstat/internal/eventstore"
	"github.com/4ltena/projstat/internal/health"
	"github.com/4ltena/projstat/internal/model"
	"github.com/4ltena/projstat/internal/paths"
	"github.com/4ltena/projstat/internal/session"
	"github.com/4ltena/projstat/internal/tui/state"
)

// subStageEN maps classify's Japanese sub-stage constants to short English
// labels for terminal-width rendering. classify.go owns the constants; this
// mapping never changes them.
var subStageEN = map[string]string{
	classify.SubIdea:   "1 Idea",
	classify.SubSpec:   "2 Spec",
	classify.SubPlan:   "3 Plan",
	classify.SubImpl:   "4 Impl",
	classify.SubReview: "5 Review",
	classify.SubDone:   "6 Done",
	classify.SubMaint:  "7 Maint",
}

// subStageLabel returns the short English label for sub, or sub itself when
// it is not one of the seven known constants (e.g. the "missing path"
// placeholder board.Build writes).
func subStageLabel(sub string) string {
	if v, ok := subStageEN[sub]; ok {
		return v
	}
	return sub
}

// nextActionWidth is the rune width a next-action line is wrapped to for
// terminal display. It is not a display-width (go-runewidth is not a direct
// dependency here) — for the Japanese text these lines usually carry, a rune
// count is close enough for a soft wrap that is never padded or aligned.
const nextActionWidth = 100

// nextActionMaxRows bounds the rendered next-action block regardless of how
// many lines currentdoc handed back or how long each one is. The full text is
// never altered — only the text rendering here is capped; JSON keeps it whole.
const nextActionMaxRows = 6

// taskRowCap bounds how many task rows are printed per attention project.
const taskRowCap = 5

// gitSummary is the git evidence shown for one attention row.
type gitSummary struct {
	Branch           string `json:"branch"`
	Dirty            bool   `json:"dirty"`
	CommitCount      int    `json:"commitCount"`
	Ahead            int    `json:"ahead"`
	HasUpstream      bool   `json:"hasUpstream"`
	LastActivityUnix int64  `json:"lastActivityUnix"`
}

// attentionRow is one project surfaced in the Attention section.
type attentionRow struct {
	Path          string       `json:"path"`
	Name          string       `json:"name,omitempty"`
	Level         health.Level `json:"level"`
	SubStage      string       `json:"subStage"`
	SubStageEN    string       `json:"subStageEn"`
	Reasons       []string     `json:"reasons,omitempty"`
	Git           gitSummary   `json:"git"`
	NextAction    []string     `json:"nextAction,omitempty"`
	Tasks         []model.Task `json:"tasks,omitempty"`
	// TasksSource is "progress" or "plan" (see model.Signals.TasksSource).
	// TasksTotal/TasksComplete only carry a meaningful ratio when this is
	// "progress" — a plan's checkboxes track worker steps, not completion,
	// and are never counted, so both fields stay 0 and are omitted for a
	// "plan" source rather than rendering a false "0/0".
	TasksSource   string `json:"tasksSource,omitempty"`
	TasksTotal    int    `json:"tasksTotal,omitempty"`
	TasksComplete int    `json:"tasksComplete,omitempty"`
}

// activeRow is one project surfaced in the Active projects section.
type activeRow struct {
	Path       string       `json:"path"`
	Name       string       `json:"name,omitempty"`
	Level      health.Level `json:"level"`
	Stage      model.Stage  `json:"stage"`
	SubStage   string       `json:"subStage"`
	SubStageEN string       `json:"subStageEn"`
}

// summaryView is the top-of-report counts.
type summaryView struct {
	Total        int            `json:"total"`
	ByLevel      map[string]int `json:"byLevel"`
	LiveSessions int            `json:"liveSessions"`
}

// coverageView is the footer: how many projects have each kind of evidence.
type coverageView struct {
	Total          int `json:"total"`
	WithTasks      int `json:"withTasks"`
	WithDoc        int `json:"withDoc"`
	WithNextAction int `json:"withNextAction"`
}

// healthReport is the whole `health` command output, text or JSON.
type healthReport struct {
	Summary   summaryView    `json:"summary"`
	Attention []attentionRow `json:"attention"`
	Active    []activeRow    `json:"active"`
	Coverage  coverageView   `json:"coverage"`
}

// runHealth prints every project's health verdict, an Attention section for
// what needs a look, an Active projects section, and a coverage footer. It
// mirrors runClassify's shape: parse flags, resolve root, load config, build
// the board, and write to the handed stdout/stderr.
func runHealth(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("health", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print JSON")
	all := fs.Bool("all", false, "include dormant and done projects in the active section")
	rootFlag := fs.String("root", "", "projects root directory")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 1
	}

	root := mustResolveRoot(*rootFlag)
	cfg, _, err := config.Inspect(filepath.Join(root, "projects.toml"), root)
	if err != nil {
		fmt.Fprintf(stderr, "config: %v\n", err)
		return 1
	}

	now := time.Now().Unix()
	projects := board.Build(cfg, root, now)
	live, sessionsByPath := sessionsByProject(root, cfg.Projects, now)

	report := buildHealthReport(projects, sessionsByPath, live, now, *all)

	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fmt.Fprintf(stderr, "encode: %v\n", err)
			return 1
		}
		return 0
	}

	renderHealth(stdout, report)
	return 0
}

// sessionsByProject reads the event log, derives every live session, and
// groups them by the project each one resolves to. This is the one place
// that does that resolution — via config.ResolveProject, which walks
// worktrees and resolves symlinks — because internal/tui/state deliberately
// has no opinion about it (see state.Build's doc comment). Every failure
// here is non-fatal — no state home, no event log directory, an unreadable
// segment — they all yield an empty result rather than an error, so the
// health report still renders. On a machine with no event log yet, live is
// legitimately 0; that is the expected value, not a sign anything broke.
func sessionsByProject(root string, projects []config.Project, now int64) (live int, byPath map[string][]session.Session) {
	byPath = map[string][]session.Session{}

	home, err := paths.StateHome()
	if err != nil {
		return 0, byPath
	}
	evs, _, err := eventstore.ReadAll(paths.EventsDir(home))
	if err != nil {
		return 0, byPath
	}

	derived := session.Derive(evs, now)
	live = len(derived)
	for _, s := range derived {
		pc, ok := config.ResolveProject(s.CWD, root, projects)
		if !ok {
			continue
		}
		byPath[pc.Path] = append(byPath[pc.Path], s)
	}
	return live, byPath
}

// buildHealthReport is the pure core: given the board and the sessions
// already grouped by project, it builds a state.Snapshot, reads the
// Attention and Active sections off it, and tallies coverage. It touches no
// filesystem and no clock beyond the nowUnix it is handed, so tests can
// build projects as literals.
//
// Health derivation, the three-source Attention selection, and the Active
// filter all live in internal/tui/state now — this command used to carry its
// own copy of all three, and two implementations of "what deserves
// attention" would only ever drift apart.
func buildHealthReport(projects []model.Project, sessions map[string][]session.Session, liveSessions int, nowUnix int64, all bool) healthReport {
	// DocNotUpdated is a Stop-hook-time fact ("work landed without a doc
	// update") that is not reconstructable from the stored event log, so
	// state.Build never sets it here — never true, never a false positive.
	snap := state.Build(projects, sessions, nil, nil, nowUnix)

	byLevel := map[string]int{
		health.Unknown.String():  0,
		health.Dormant.String():  0,
		health.OnTrack.String():  0,
		health.AtRisk.String():   0,
		health.OffTrack.String(): 0,
	}
	for _, r := range snap.Rows {
		byLevel[r.Health.Level.String()]++
	}

	var attention []attentionRow
	for _, r := range snap.Attention() {
		attention = append(attention, toAttentionRow(r))
	}

	// state.Snapshot.Active() always excludes Dormant, Unknown, and done —
	// it has no -all equivalent, since that flag belongs to this command's
	// rendering, not to what the board considers "active". -all falls back to
	// every row, sorted the same way Active() and Attention() are: raw
	// board-insertion order here would be the only view on the whole command
	// not ranked by severity and recency.
	activeRows := snap.Active()
	if all {
		activeRows = append([]state.Row(nil), snap.Rows...)
		sortAllRows(activeRows)
	}
	var active []activeRow
	for _, r := range activeRows {
		active = append(active, activeRow{
			Path: r.Path, Name: r.Name, Level: r.Health.Level,
			Stage: r.Stage, SubStage: r.SubStage, SubStageEN: subStageLabel(r.SubStage),
		})
	}

	coverage := coverageView{Total: len(projects)}
	for _, p := range projects {
		if len(p.Signals.Tasks) > 0 {
			coverage.WithTasks++
		}
		if p.Signals.Doc.Source != "" {
			coverage.WithDoc++
		}
		if len(p.Signals.Doc.NextAction) > 0 {
			coverage.WithNextAction++
		}
	}

	return healthReport{
		Summary:   summaryView{Total: len(projects), ByLevel: byLevel, LiveSessions: liveSessions},
		Attention: attention,
		Active:    active,
		Coverage:  coverage,
	}
}

// sortAllRows orders rows the way state.Snapshot.Attention and .Active both
// already do: pinned first, then explicit priority, then health severity,
// then most recently touched. It duplicates state's unexported sortRows
// rather than exporting it, since this command is the only -all caller and
// state's production code is out of scope for this change.
func sortAllRows(rows []state.Row) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.Annotation.Pinned != b.Annotation.Pinned {
			return a.Annotation.Pinned
		}
		if a.Annotation.Priority != b.Annotation.Priority {
			return a.Annotation.Priority > b.Annotation.Priority
		}
		if a.Health.Level != b.Health.Level {
			return healthSeverity(a.Health.Level) > healthSeverity(b.Health.Level)
		}
		return a.Signals.LastActivityUnix > b.Signals.LastActivityUnix
	})
}

// healthSeverity mirrors state's unexported severity ranking: OffTrack is
// the most severe, Dormant the least.
func healthSeverity(l health.Level) int {
	switch l {
	case health.OffTrack:
		return 4
	case health.AtRisk:
		return 3
	case health.Unknown:
		return 2
	case health.OnTrack:
		return 1
	default: // Dormant
		return 0
	}
}

func toAttentionRow(r state.Row) attentionRow {
	s := r.Signals
	return attentionRow{
		Path:       r.Path,
		Name:       r.Name,
		Level:      r.Health.Level,
		SubStage:   r.SubStage,
		SubStageEN: subStageLabel(r.SubStage),
		Reasons:    r.Health.Reasons,
		Git: gitSummary{
			Branch:           s.Branch,
			Dirty:            s.Dirty,
			CommitCount:      s.CommitCount,
			Ahead:            s.Ahead,
			HasUpstream:      s.HasUpstream,
			LastActivityUnix: s.LastActivityUnix,
		},
		NextAction:    s.Doc.NextAction,
		Tasks:         s.Tasks,
		TasksSource:   s.TasksSource,
		TasksTotal:    s.TasksTotal,
		TasksComplete: s.TasksComplete,
	}
}

// renderHealth writes the text form of report.
func renderHealth(w io.Writer, report healthReport) {
	fmt.Fprintf(w, "%d projects — unknown %d · dormant %d · on-track %d · at-risk %d · off-track %d · sessions %d\n",
		report.Summary.Total,
		report.Summary.ByLevel[health.Unknown.String()],
		report.Summary.ByLevel[health.Dormant.String()],
		report.Summary.ByLevel[health.OnTrack.String()],
		report.Summary.ByLevel[health.AtRisk.String()],
		report.Summary.ByLevel[health.OffTrack.String()],
		report.Summary.LiveSessions,
	)

	fmt.Fprintf(w, "\nAttention (%d)\n", len(report.Attention))
	for _, row := range report.Attention {
		fmt.Fprintf(w, "\n%s  [%s]\n", row.Path, row.Level)
		fmt.Fprintf(w, "  %s (%s)\n", row.SubStageEN, row.SubStage)
		fmt.Fprintf(w, "  git: branch=%s dirty=%t commits=%d ahead=%d upstream=%t\n",
			row.Git.Branch, row.Git.Dirty, row.Git.CommitCount, row.Git.Ahead, row.Git.HasUpstream)
		for _, reason := range row.Reasons {
			fmt.Fprintf(w, "  reason: %s\n", reason)
		}
		renderNextAction(w, row.NextAction)
		renderTasks(w, row.Tasks, row.TasksComplete, row.TasksTotal, row.TasksSource)
	}

	fmt.Fprintf(w, "\nActive projects (%d)\n", len(report.Active))
	for _, row := range report.Active {
		fmt.Fprintf(w, "  %-32s %-9s %-8s %s\n", row.Path, row.Level, row.SubStageEN, row.Stage)
	}

	fmt.Fprintf(w, "\ncoverage: tasks %d/%d · doc %d/%d · next-action %d/%d\n",
		report.Coverage.WithTasks, report.Coverage.Total,
		report.Coverage.WithDoc, report.Coverage.Total,
		report.Coverage.WithNextAction, report.Coverage.Total,
	)
}

func renderNextAction(w io.Writer, lines []string) {
	if len(lines) == 0 {
		return
	}
	fmt.Fprintln(w, "  next action:")
	rows, _ := wrapNextAction(lines, nextActionWidth, nextActionMaxRows)
	for _, r := range rows {
		fmt.Fprintf(w, "    %s\n", r)
	}
}

// wrapNextAction wraps lines to width runes each and caps the total rendered
// rows at maxRows, replacing the tail with a count marker when it does not
// fit. It only bounds the terminal rendering: the source lines (and the JSON
// output) are never altered.
func wrapNextAction(lines []string, width, maxRows int) (rows []string, truncated bool) {
	for _, line := range lines {
		rows = append(rows, wrapRunes(line, width)...)
	}
	if len(rows) <= maxRows || maxRows <= 0 {
		return rows, false
	}
	cut := len(rows) - (maxRows - 1)
	rows = rows[:maxRows-1]
	rows = append(rows, fmt.Sprintf("… %d more line(s), truncated", cut))
	return rows, true
}

// wrapRunes hard-wraps s to width runes per row. It counts runes rather than
// display width (see nextActionWidth) and does not attempt word breaks: the
// Japanese text these lines usually carry has no spaces to break on.
func wrapRunes(s string, width int) []string {
	if width <= 0 {
		return []string{s}
	}
	runes := []rune(s)
	if len(runes) == 0 {
		return nil
	}
	var out []string
	for len(runes) > width {
		out = append(out, string(runes[:width]))
		runes = runes[width:]
	}
	out = append(out, string(runes))
	return out
}

// renderTasks prints the task rows for one attention project. When source is
// "progress", complete/total is a real completion ratio and is shown as one.
// Any other source (currently only "plan") means the rows came from a plan's
// checkboxes, which track steps a worker ticks off rather than completion —
// total/complete are always 0 for that source (see model.Signals.TasksSource)
// and printing them as a ratio would read as "0 of 0 tasks" above a list of
// tasks. Instead say where the rows came from and how many there are.
func renderTasks(w io.Writer, tasks []model.Task, complete, total int, source string) {
	if len(tasks) == 0 {
		return
	}
	if source == "progress" {
		fmt.Fprintf(w, "  tasks (%d/%d):\n", complete, total)
	} else {
		fmt.Fprintf(w, "  tasks (%d, from latest plan):\n", len(tasks))
	}
	shown := tasks
	more := 0
	if len(shown) > taskRowCap {
		more = len(shown) - taskRowCap
		shown = shown[:taskRowCap]
	}
	for _, t := range shown {
		fmt.Fprintf(w, "    #%d [%s] %s\n", t.Number, t.State, t.Title)
	}
	if more > 0 {
		fmt.Fprintf(w, "    … %d more\n", more)
	}
}

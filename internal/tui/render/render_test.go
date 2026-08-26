package render

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/4ltena/projstat/internal/classify"
	"github.com/4ltena/projstat/internal/health"
	"github.com/4ltena/projstat/internal/model"
	"github.com/4ltena/projstat/internal/session"
	"github.com/4ltena/projstat/internal/tui/state"
)

func TestSubStageLabelCoversEveryConstant(t *testing.T) {
	want := map[string]string{
		classify.SubIdea:   "1 Idea",
		classify.SubSpec:   "2 Spec",
		classify.SubPlan:   "3 Plan",
		classify.SubImpl:   "4 Impl",
		classify.SubReview: "5 Review",
		classify.SubDone:   "6 Done",
		classify.SubMaint:  "7 Maint",
	}
	for jp, en := range want {
		if got := SubStageLabel(jp); got != en {
			t.Errorf("SubStageLabel(%q) = %q, want %q", jp, got, en)
		}
	}
}

func TestSubStageLabelKeepsUnknownValues(t *testing.T) {
	if got := SubStageLabel("不明（要確認）"); got != "?" {
		t.Errorf("got %q, want %q", got, "?")
	}
}

func TestHealthMarkIsOneColumnWide(t *testing.T) {
	for _, l := range []health.Level{health.Unknown, health.Dormant, health.OnTrack, health.AtRisk, health.OffTrack} {
		if got := Width(HealthMark(l)); got != 1 {
			t.Errorf("HealthMark(%v) has width %d, want 1", l, got)
		}
	}
}

// TestWrapMeasuresGraphemeClustersNotRunes guards against wrap() reverting
// to per-rune width accounting. A ZWJ family emoji (man+ZWJ+woman+ZWJ+girl+
// ZWJ+boy) renders as one 2-column cluster, but summed rune by rune — each
// of the four people code points plus two invisible ZWJs — it comes to 8
// columns, 4x over. A flag emoji (two regional-indicator code points) is
// one 2-column cluster but sums to 4, 2x over. Rune-width accounting
// doesn't currently split a cluster across rows (the overcount just wraps
// early), but it does wrap well before it needs to, which this test catches
// directly by counting rows.
func TestWrapMeasuresGraphemeClustersNotRunes(t *testing.T) {
	family := "\U0001F468‍\U0001F469‍\U0001F467‍\U0001F466" // 👨‍👩‍👧‍👦
	flag := "\U0001F1EF\U0001F1F5"                                        // 🇯🇵

	for _, seq := range []struct {
		name    string
		cluster string
	}{
		{"ZWJ family emoji", family},
		{"flag emoji", flag},
	} {
		t.Run(seq.name, func(t *testing.T) {
			if got := Width(seq.cluster); got != 2 {
				t.Fatalf("test setup: Width(%s) = %d, want 2", seq.name, got)
			}
			for _, w := range []int{24, 40, 80} {
				n := w // n clusters of width 2 is exactly 2w columns: two full rows, no remainder.
				s := strings.Repeat(seq.cluster, n)
				rows := wrap(s, w)
				if len(rows) != 2 {
					t.Errorf("w=%d: wrap produced %d rows for %d columns of true content, want 2 (rune-width accounting overcounts and wraps far earlier)", w, len(rows), n*2)
				}
				var rebuilt strings.Builder
				for i, row := range rows {
					if Width(row) != w {
						t.Errorf("w=%d row %d: width = %d, want %d: %q", w, i, Width(row), w, row)
					}
					rebuilt.WriteString(strings.TrimRight(row, " "))
				}
				if rebuilt.String() != s {
					t.Errorf("w=%d: wrapped rows do not reconstruct the input — a cluster was split, dropped, or duplicated", w)
				}
			}
		})
	}
}

func TestProjectListGolden(t *testing.T) {
	rows := goldenRows()
	for _, w := range []int{40, 80} {
		t.Run(fmt.Sprintf("w%d", w), func(t *testing.T) {
			got := strings.Join(ProjectList(rows, w), "\n") + "\n"
			for i, line := range ProjectList(rows, w) {
				if Width(line) != w {
					t.Errorf("line %d has width %d, want exactly %d: %q", i, Width(line), w, line)
				}
			}
			golden(t, fmt.Sprintf("projectlist_w%d.txt", w), got)
		})
	}
}

func TestDetailCapsTheNextActionBlock(t *testing.T) {
	// Real corpus shape: a single next-action line of 415 characters. At 80
	// columns it wraps to six rows on its own; three of them would bury the
	// pane.
	long := strings.Repeat("あ", 200)
	r := goldenRows()[0]
	r.Signals.Doc.NextAction = []string{long, long, long}

	rows := Detail(r, 80)
	n := 0
	for _, line := range rows {
		if strings.HasPrefix(line, "  ") && strings.TrimSpace(line) != "" {
			n++
		}
	}
	if n > MaxNextActionRows {
		t.Errorf("next-action block rendered %d rows, want at most %d", n, MaxNextActionRows)
	}
	joined := strings.Join(rows, "\n")
	if !strings.Contains(joined, "… more in the document") {
		t.Error("a truncated block must say it was truncated")
	}
}

// TestDetailOmitsTheRatioForAPlanSourcedRow covers the defect visible in a
// real tmux run: a project with no progress.md gets its task rows from its
// newest plan document instead, and TasksTotal/TasksComplete stay 0 for that
// source (model.Signals.TasksCountsAreReal) — printing them as "tasks 0/0"
// above nine real task rows misrepresents the project as having none done
// out of none. Detail must say the rows came from a plan instead.
func TestDetailOmitsTheRatioForAPlanSourcedRow(t *testing.T) {
	r := goldenRows()[0]
	r.Signals.TasksSource = "plan"
	r.Signals.TasksTotal = 0
	r.Signals.TasksComplete = 0
	r.Signals.Tasks = []model.Task{
		{Number: 1, Title: "first plan step", State: "pending"},
		{Number: 2, Title: "second plan step", State: "in-progress"},
	}

	joined := strings.Join(Detail(r, 80), "\n")
	if strings.Contains(joined, "0/0") {
		t.Errorf("Detail rendered a meaningless 0/0 ratio for a plan-sourced row:\n%s", joined)
	}
	if !strings.Contains(joined, "from latest plan") {
		t.Errorf("Detail did not say the task rows came from a plan:\n%s", joined)
	}
	for _, want := range []string{"first plan step", "second plan step"} {
		if !strings.Contains(joined, want) {
			t.Errorf("Detail dropped a real plan-sourced task row %q:\n%s", want, joined)
		}
	}
}

// TestDetailShowsTheRatioForAProgressSourcedRow is the other half: a real
// completion ratio (TasksSource == "progress") must still be shown as one.
func TestDetailShowsTheRatioForAProgressSourcedRow(t *testing.T) {
	r := goldenRows()[0]
	r.Signals.TasksSource = "progress"
	r.Signals.TasksTotal = 8
	r.Signals.TasksComplete = 2

	joined := strings.Join(Detail(r, 80), "\n")
	if !strings.Contains(joined, "tasks 2/8") {
		t.Errorf("Detail did not show the real completion ratio for a progress-sourced row:\n%s", joined)
	}
}

func TestDetailGolden(t *testing.T) {
	r := goldenRows()[0]
	for _, w := range []int{40, 80} {
		t.Run(fmt.Sprintf("w%d", w), func(t *testing.T) {
			got := strings.Join(Detail(r, w), "\n") + "\n"
			golden(t, fmt.Sprintf("detail_w%d.txt", w), got)
		})
	}
}

func TestSessionListGolden(t *testing.T) {
	const now = int64(1787000000)
	sessions := []session.Session{
		{SID: "s1", CWD: "/p/codex/polaris",
			Status: session.Blocked, BlockedOn: "permission", Since: now - 8000},
		{SID: "s2", CWD: "/p/school/internships/jigjig/sabera-music-search",
			Status: session.Running, Since: now - 41},
		// A second session in the same project as s1, identical to it in
		// every field but SID — this user runs Claude and Codex side by
		// side, and Engine doesn't exist on session.Session (it does not
		// exist anywhere on this branch), so SID is the only thing left
		// that can tell them apart.
		{SID: "s3-codex", CWD: "/p/codex/polaris",
			Status: session.Blocked, BlockedOn: "permission", Since: now - 8000},
	}
	for _, w := range []int{24, 40} {
		t.Run(fmt.Sprintf("w%d", w), func(t *testing.T) {
			lines := SessionList(sessions, now, w)
			for i, line := range lines {
				if Width(line) != w {
					t.Errorf("line %d width = %d, want %d: %q", i, Width(line), w, line)
				}
			}
			if lines[0] == lines[2] {
				t.Errorf("two sessions in the same project rendered identically: %q", lines[0])
			}
			got := strings.Join(lines, "\n") + "\n"
			golden(t, fmt.Sprintf("sessionlist_w%d.txt", w), got)
		})
	}
}

func TestTaskListGolden(t *testing.T) {
	tasks := goldenRows()[0].Signals.Tasks
	for _, w := range []int{24, 40} {
		t.Run(fmt.Sprintf("w%d", w), func(t *testing.T) {
			for i, line := range TaskList(tasks, w) {
				if Width(line) != w {
					t.Errorf("line %d width = %d, want %d: %q", i, Width(line), w, line)
				}
			}
			got := strings.Join(TaskList(tasks, w), "\n") + "\n"
			golden(t, fmt.Sprintf("tasklist_w%d.txt", w), got)
		})
	}
}

// golden compares against testdata, rewriting it when -update is passed.
func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.MkdirAll("testdata", 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run: go test ./internal/tui/render -update)", err)
	}
	if got != string(want) {
		t.Errorf("golden mismatch for %s\n--- got ---\n%s\n--- want ---\n%s", name, got, want)
	}
}

var update = flag.Bool("update", false, "rewrite the golden files")

func goldenRows() []state.Row {
	const now = int64(1787000000)
	return []state.Row{
		{
			Path: "tools/projstat", Name: "projstat", Category: "tools",
			Stage: model.StageCoding, SubStage: classify.SubReview,
			Signals: model.Signals{
				IsGitRepo: true, Branch: "feat/console", OnFeatureBranch: true,
				Dirty: true, CommitCount: 59, HasUpstream: true, Ahead: 3,
				LastActivityUnix: now - 37*86400,
				TasksTotal:       9, TasksComplete: 4, TasksSource: "progress",
				Doc: model.DocInfo{
					Source:      "docs/superpowers/CURRENT.md",
					UpdatedUnix: now - 37*86400,
					NextAction:  []string{"二段階確認と削除結果の実機確認のみ利用者側に残る。"},
				},
				Tasks: []model.Task{
					{Number: 1, Title: "PTY lifecycle", State: "complete"},
					{Number: 5, Title: "実機確認", State: "in-progress"},
					{Number: 6, Title: "tab delete UI", State: "pending"},
				},
			},
			Health: health.Health{
				Level:   health.OffTrack,
				Reasons: []string{"waiting on a merge decision for 37 days"},
			},
		},
		{
			Path: "school/internships/jigjig/sabera-presentation-copilot",
			Name: "sabera-presentation-copilot", Category: "school",
			Stage: model.StageCoding, SubStage: classify.SubImpl,
			Signals: model.Signals{
				IsGitRepo: true, Branch: "feat/mvp-vertical-slice", OnFeatureBranch: true,
				Dirty: true, CommitCount: 31, HasUpstream: true, Ahead: 2,
				LastActivityUnix: now - 3*86400,
			},
			Health: health.Health{Level: health.OnTrack},
		},
		{
			Path: "products/ideaflow", Name: "products/ideaflow",
			Unregistered: true,
			Health:       health.Health{Level: health.Unknown},
		},
	}
}

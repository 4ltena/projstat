package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/4ltena/projstat/internal/classify"
	"github.com/4ltena/projstat/internal/health"
	"github.com/4ltena/projstat/internal/model"
	"github.com/4ltena/projstat/internal/session"
	"github.com/4ltena/projstat/internal/tui/render"
)

const testNow = int64(1787000000) // fixed clock, matches internal/health's test convention

func testDay(n int64) int64 { return testNow - n*86400 }

// TestBuildHealthReportAttentionSelection covers the three sources of an
// Attention row (OffTrack, AtRisk, and the never-pushed third source that
// applies regardless of level) and that only those three show up: an
// on-track project, a dormant project with too little never-pushed history,
// and a project with neither git nor a doc (Unknown) must all be excluded.
func TestBuildHealthReportAttentionSelection(t *testing.T) {
	offTrack := model.Project{
		Path: "off-track-proj", Name: "OffTrack", Stage: model.StageCoding, SubStage: classify.SubImpl,
		Signals: model.Signals{IsGitRepo: true, Branch: "main", LastActivityUnix: testDay(1)},
	}
	atRisk := model.Project{
		Path: "at-risk-proj", Name: "AtRisk", Stage: model.StageCoding, SubStage: classify.SubImpl,
		Signals: model.Signals{IsGitRepo: true, Branch: "main", LastActivityUnix: testDay(2)},
	}
	dormantNeverPushed := model.Project{
		Path: "dormant-never-pushed", Name: "DormantNeverPushed", Stage: model.StageCoding, SubStage: classify.SubImpl,
		Signals: model.Signals{
			IsGitRepo: true, Branch: "main", HasUpstream: false, CommitCount: 213,
			// Long past InFlightSeconds and not on a feature branch: parked, so
			// Derive returns Dormant on its own — only the never-pushed third
			// source is expected to pull this one into Attention.
			LastActivityUnix: testDay(400),
		},
	}
	dormantTooFewCommits := model.Project{
		Path: "dormant-few-commits", Name: "DormantFewCommits", Stage: model.StageCoding, SubStage: classify.SubImpl,
		Signals: model.Signals{
			IsGitRepo: true, Branch: "main", HasUpstream: false, CommitCount: health.NeverPushedCommits - 1,
			LastActivityUnix: testDay(400),
		},
	}
	onTrack := model.Project{
		Path: "on-track-proj", Name: "OnTrack", Stage: model.StageCoding, SubStage: classify.SubImpl,
		Signals: model.Signals{IsGitRepo: true, Branch: "main", HasUpstream: true, LastActivityUnix: testDay(1)},
	}
	unknown := model.Project{
		Path: "unknown-proj", Name: "Unknown", Stage: model.StagePlanning, SubStage: classify.SubIdea,
		Signals: model.Signals{},
	}

	projects := []model.Project{offTrack, atRisk, dormantNeverPushed, dormantTooFewCommits, onTrack, unknown}
	sessions := map[string][]session.Session{
		"off-track-proj": {{Status: session.Failed}},
		"at-risk-proj":   {{Status: session.Blocked}},
	}

	report := buildHealthReport(projects, sessions, 2, testNow, false)

	if len(report.Attention) != 3 {
		var got []string
		for _, r := range report.Attention {
			got = append(got, r.Path+"="+r.Level.String())
		}
		t.Fatalf("Attention = %v (%d rows), want 3", got, len(report.Attention))
	}

	// Severity order: OffTrack, then AtRisk, then the never-pushed Dormant row.
	wantOrder := []string{"off-track-proj", "at-risk-proj", "dormant-never-pushed"}
	for i, path := range wantOrder {
		if report.Attention[i].Path != path {
			t.Errorf("Attention[%d].Path = %q, want %q", i, report.Attention[i].Path, path)
		}
	}
	if report.Attention[0].Level != health.OffTrack {
		t.Errorf("Attention[0].Level = %v, want OffTrack", report.Attention[0].Level)
	}
	if report.Attention[1].Level != health.AtRisk {
		t.Errorf("Attention[1].Level = %v, want AtRisk", report.Attention[1].Level)
	}
	if report.Attention[2].Level != health.Dormant {
		t.Errorf("Attention[2].Level = %v, want Dormant", report.Attention[2].Level)
	}

	if report.Summary.Total != len(projects) {
		t.Errorf("Summary.Total = %d, want %d", report.Summary.Total, len(projects))
	}
	if report.Summary.LiveSessions != 2 {
		t.Errorf("Summary.LiveSessions = %d, want 2", report.Summary.LiveSessions)
	}
}

// TestBuildHealthReportAttentionRecencySort covers the secondary sort key:
// within the same severity, the most recently active project sorts first.
func TestBuildHealthReportAttentionRecencySort(t *testing.T) {
	older := model.Project{
		Path: "off-track-older", SubStage: classify.SubImpl,
		Signals: model.Signals{IsGitRepo: true, Branch: "main", LastActivityUnix: testDay(10)},
	}
	newer := model.Project{
		Path: "off-track-newer", SubStage: classify.SubImpl,
		Signals: model.Signals{IsGitRepo: true, Branch: "main", LastActivityUnix: testDay(1)},
	}
	sessions := map[string][]session.Session{
		"off-track-older": {{Status: session.Failed}},
		"off-track-newer": {{Status: session.Failed}},
	}
	report := buildHealthReport([]model.Project{older, newer}, sessions, 0, testNow, false)
	if len(report.Attention) != 2 {
		t.Fatalf("Attention has %d rows, want 2", len(report.Attention))
	}
	if report.Attention[0].Path != "off-track-newer" || report.Attention[1].Path != "off-track-older" {
		t.Fatalf("Attention order = [%s, %s], want the more recently active project first",
			report.Attention[0].Path, report.Attention[1].Path)
	}
}

// TestBuildHealthReportActiveFilter covers section 4's default filter
// (excludes Dormant, Unknown, and stage "done") and the -all override that
// includes everything. Unknown means no evidence at all — neither a git repo
// nor a current-state doc — and was previously let through by the default
// filter (it is neither Dormant nor stage done), which let every
// unknown-health project dominate the Active section.
func TestBuildHealthReportActiveFilter(t *testing.T) {
	inFlight := model.Project{
		Path: "in-flight", Stage: model.StageCoding, SubStage: classify.SubImpl,
		Signals: model.Signals{IsGitRepo: true, Branch: "main", HasUpstream: true, LastActivityUnix: testDay(1)},
	}
	dormant := model.Project{
		Path: "dormant", Stage: model.StageCoding, SubStage: classify.SubImpl,
		Signals: model.Signals{IsGitRepo: true, Branch: "main", HasUpstream: true, LastActivityUnix: testDay(400)},
	}
	done := model.Project{
		Path: "done", Stage: model.StageDone, SubStage: classify.SubDone,
		Signals: model.Signals{IsGitRepo: true, Branch: "main", HasUpstream: true, LastActivityUnix: testDay(1)},
	}
	unknown := model.Project{
		Path: "unknown-proj", Stage: model.StageCoding, SubStage: classify.SubImpl,
		Signals: model.Signals{}, // neither a git repo nor a doc: health.Derive returns Unknown
	}
	projects := []model.Project{inFlight, dormant, done, unknown}

	report := buildHealthReport(projects, nil, 0, testNow, false)
	if len(report.Active) != 1 || report.Active[0].Path != "in-flight" {
		t.Fatalf("default Active = %+v, want only in-flight", report.Active)
	}
	for _, row := range report.Active {
		if row.Path == "unknown-proj" {
			t.Errorf("default Active includes unknown-proj, want it excluded (Level=%v)", row.Level)
		}
	}

	all := buildHealthReport(projects, nil, 0, testNow, true)
	if len(all.Active) != 4 {
		t.Fatalf("-all Active has %d rows, want 4", len(all.Active))
	}
	foundUnknown := false
	for _, row := range all.Active {
		if row.Path == "unknown-proj" {
			foundUnknown = true
		}
	}
	if !foundUnknown {
		t.Errorf("-all Active = %+v, want unknown-proj present", all.Active)
	}
}

// TestSubStageLabel covers the Japanese-to-English sub-stage mapping for all
// seven constants plus an unrecognised value falling back to itself.
func TestSubStageLabel(t *testing.T) {
	cases := map[string]string{
		classify.SubIdea:   "1 Idea",
		classify.SubSpec:   "2 Spec",
		classify.SubPlan:   "3 Plan",
		classify.SubImpl:   "4 Impl",
		classify.SubReview: "5 Review",
		classify.SubDone:   "6 Done",
		classify.SubMaint:  "7 Maint",
		"不明（要確認）":          "不明（要確認）", // unmapped value passes through unchanged
	}
	for sub, want := range cases {
		if got := subStageLabel(sub); got != want {
			t.Errorf("subStageLabel(%q) = %q, want %q", sub, got, want)
		}
	}
}

// TestWrapNextActionRealWorldLongLine uses the exact 415-character length
// called out in the brief (the longest real next-action line on the board)
// to verify wrapping stays under the row cap without any truncation marker.
func TestWrapNextActionRealWorldLongLine(t *testing.T) {
	line := strings.Repeat("あ", 415)
	rows, truncated := wrapNextAction([]string{line}, nextActionWidth, render.MaxNextActionRows)

	if truncated {
		t.Errorf("truncated = true, want false: a single 415-rune line at width %d fits in %d rows", nextActionWidth, render.MaxNextActionRows)
	}
	wantRows := 5 // ceil(415/100)
	if len(rows) != wantRows {
		t.Fatalf("len(rows) = %d, want %d", len(rows), wantRows)
	}
	for i, r := range rows {
		if n := len([]rune(r)); n > nextActionWidth {
			t.Errorf("rows[%d] is %d runes, want <= %d", i, n, nextActionWidth)
		}
	}
	if got := len([]rune(strings.Join(rows, ""))); got != 415 {
		t.Errorf("rejoined rows total %d runes, want 415 (no text lost)", got)
	}
}

// TestWrapNextActionCapsAndMarksTheCut covers the 6-row cap itself: content
// that wraps to more than render.MaxNextActionRows rows must be cut down to
// exactly render.MaxNextActionRows, with the last row a marker naming how
// much was cut.
func TestWrapNextActionCapsAndMarksTheCut(t *testing.T) {
	lines := []string{strings.Repeat("a", 350), strings.Repeat("b", 350)} // 4 rows each at width 100 = 8 rows
	rows, truncated := wrapNextAction(lines, nextActionWidth, render.MaxNextActionRows)

	if !truncated {
		t.Fatal("truncated = false, want true")
	}
	if len(rows) != render.MaxNextActionRows {
		t.Fatalf("len(rows) = %d, want %d", len(rows), render.MaxNextActionRows)
	}
	last := rows[len(rows)-1]
	if !strings.Contains(last, "3") {
		t.Errorf("last row = %q, want it to mention the 3 rows cut (8 wrapped - 5 kept)", last)
	}
}

// TestRenderTasksCap covers the 5-task-row cap with an "N more" marker.
func TestRenderTasksCap(t *testing.T) {
	var tasks []model.Task
	for i := 1; i <= 8; i++ {
		tasks = append(tasks, model.Task{Number: i, Title: "task", State: "pending"})
	}
	var buf bytes.Buffer
	renderTasks(&buf, tasks, 2, 8, true)
	out := buf.String()

	for i := 1; i <= 5; i++ {
		if !strings.Contains(out, "#"+strconv.Itoa(i)+" ") {
			t.Errorf("output missing task #%d:\n%s", i, out)
		}
	}
	for i := 6; i <= 8; i++ {
		if strings.Contains(out, "#"+strconv.Itoa(i)+" ") {
			t.Errorf("output should not list task #%d beyond the cap:\n%s", i, out)
		}
	}
	if !strings.Contains(out, "3 more") {
		t.Errorf("output missing the cut marker for 3 more tasks:\n%s", out)
	}
}

// TestRenderTasksProgressSourceShowsRatio covers the "progress" source: the
// completion ratio is real (from .superpowers/sdd/progress.md) and must be
// shown.
func TestRenderTasksProgressSourceShowsRatio(t *testing.T) {
	tasks := []model.Task{{Number: 1, Title: "task", State: "done"}}
	var buf bytes.Buffer
	renderTasks(&buf, tasks, 2, 8, true)
	out := buf.String()
	if !strings.Contains(out, "tasks (2/8):") {
		t.Errorf("output = %q, want it to contain the completion ratio \"tasks (2/8):\"", out)
	}
}

// TestRenderTasksPlanSourceOmitsRatio covers the defect from the real run
// against codex/polaris: when tasks come from a docs/superpowers/plans/*.md
// file rather than progress.md, TasksTotal/TasksComplete are always 0 (a
// plan's checkboxes track worker steps, not completion) and must not be
// rendered as a "0/0" ratio above a list of tasks. The output must instead
// say where the rows came from and how many there are.
func TestRenderTasksPlanSourceOmitsRatio(t *testing.T) {
	var tasks []model.Task
	for i := 1; i <= 9; i++ {
		tasks = append(tasks, model.Task{Number: i, Title: "task", State: "pending"})
	}
	var buf bytes.Buffer
	renderTasks(&buf, tasks, 0, 0, false)
	out := buf.String()
	if strings.Contains(out, "0/0") {
		t.Errorf("output = %q, must not render a meaningless 0/0 ratio for a plan source", out)
	}
	if !strings.Contains(out, "9") {
		t.Errorf("output = %q, want it to say how many task rows came from the plan (9)", out)
	}
	if !strings.Contains(out, "plan") {
		t.Errorf("output = %q, want it to say the rows came from a plan", out)
	}
}

// TestRunHealthJSON exercises the command end to end and checks the JSON
// output is well-formed and carries the expected top-level shape.
func TestRunHealthJSON(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "alpha")
	if err := os.MkdirAll(project, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "projects.toml"), []byte("[[project]]\npath=\"alpha\"\nname=\"alpha\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := runHealth([]string{"-json", "-root", root}, &stdout, &stderr); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, stderr.String())
	}

	var out map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, stdout.String())
	}
	for _, key := range []string{"summary", "attention", "active", "coverage"} {
		if _, ok := out[key]; !ok {
			t.Errorf("JSON output missing key %q: %+v", key, out)
		}
	}
	summary, ok := out["summary"].(map[string]any)
	if !ok {
		t.Fatalf("summary = %#v, want object", out["summary"])
	}
	if total, ok := summary["total"].(float64); !ok || total != 1 {
		t.Errorf("summary.total = %v, want 1", summary["total"])
	}
}

// TestRunHealthUnknownFlagExitsNonZero and TestRunHealthHelpExitsZero cover
// flag-parsing behavior: an unknown flag is a usage error, but -h is not.
func TestRunHealthUnknownFlagExitsNonZero(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := runHealth([]string{"-not-a-real-flag"}, &stdout, &stderr); code == 0 {
		t.Fatalf("code = 0, want non-zero; stderr = %s", stderr.String())
	}
}

func TestRunHealthHelpExitsZero(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := runHealth([]string{"-h"}, &stdout, &stderr); code != 0 {
		t.Fatalf("code = %d, want 0; stderr = %s", code, stderr.String())
	}
}

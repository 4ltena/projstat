package scan

import (
	"fmt"
	"strings"
	"testing"

	"github.com/4ltena/projstat/internal/model"
)

func TestParsePlanTasks(t *testing.T) {
	in := "" +
		"## Task 1: extract the board\n" +
		"- [x] Step 1: write the test\n" +
		"\n" +
		"### Task 2: parse the status header\n" +
		"- [ ] Step 1: write the test\n" +
		"\n" +
		"- [ ] Task 3: derive health\n"

	got, truncated := ParsePlanTasks(in)
	want := []model.Task{
		{Number: 1, Title: "extract the board", State: "pending"},
		{Number: 2, Title: "parse the status header", State: "pending"},
		{Number: 3, Title: "derive health", State: "pending"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d tasks, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("task %d: got %+v, want %+v", i, got[i], want[i])
		}
	}
	if truncated {
		t.Error("want truncated=false when the cap is not hit")
	}
}

func TestParsePlanTasksIgnoresStepLines(t *testing.T) {
	in := "- [ ] **Step 1: Write the failing test**\n- [x] Step 2: run it\n"
	if got, _ := ParsePlanTasks(in); len(got) != 0 {
		t.Errorf("step lines are not tasks, got %+v", got)
	}
}

func TestParsePlanTasksMarksCheckedBoxesComplete(t *testing.T) {
	in := "- [x] Task 1: done work\n- [ ] Task 2: open work\n"
	got, _ := ParsePlanTasks(in)
	if len(got) != 2 {
		t.Fatalf("got %d, want 2", len(got))
	}
	if got[0].State != "complete" {
		t.Errorf("checked box should be complete, got %q", got[0].State)
	}
	if got[1].State != "pending" {
		t.Errorf("unchecked box should be pending, got %q", got[1].State)
	}
}

// TestParsePlanTasksIgnoresFencedExamples is a regression test for a real
// false hit found in docs/superpowers/plans/2026-08-26-projstat-board-freshness.md:
// that plan embeds a Skill document as a ```markdown sample, and the sample
// shows a worked ledger line ("- [x] Task 4: ... — complete") to illustrate
// progress.md syntax to a human reader. That plan's real tasks are numbered
// from 23; without fence tracking, the quoted example line would surface as
// an unrelated "task 4", already marked complete, that the plan never
// defines. Task headings outside the fence must still be found.
func TestParsePlanTasksIgnoresFencedExamples(t *testing.T) {
	in := "" +
		"### Task 23: real task before the fence\n" +
		"\n" +
		"手順:\n" +
		"\n" +
		"```markdown\n" +
		"    - [x] Task 4: パーサの拡張 — complete\n" +
		"```\n" +
		"\n" +
		"### Task 24: real task after the fence\n"

	got, _ := ParsePlanTasks(in)
	want := []model.Task{
		{Number: 23, Title: "real task before the fence", State: "pending"},
		{Number: 24, Title: "real task after the fence", State: "pending"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d tasks, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("task %d: got %+v, want %+v", i, got[i], want[i])
		}
	}
	for _, task := range got {
		if task.Number == 4 {
			t.Fatalf("fenced example line leaked through as a task: %+v", got)
		}
	}
}

// TestParsePlanTasks_TaskRowsAreCappedAt200 mirrors
// TestParseProgress_TaskRowsAreCappedAt200: ParsePlanTasks must report
// truncation the same way ParseProgress does, so Collect can set
// Signals.TasksTruncated correctly regardless of which source fed the board.
func TestParsePlanTasks_TaskRowsAreCappedAt200(t *testing.T) {
	var b strings.Builder
	for i := 1; i <= 250; i++ {
		fmt.Fprintf(&b, "## Task %d: work\n", i)
	}
	got, truncated := ParsePlanTasks(b.String())
	if len(got) != 200 {
		t.Errorf("got %d tasks, want the cap of 200", len(got))
	}
	if !truncated {
		t.Error("want truncated=true when the cap is hit")
	}
}

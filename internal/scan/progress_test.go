package scan

import (
	"fmt"
	"strings"
	"testing"

	"github.com/4ltena/projstat/internal/model"
)

func TestParseProgress_PartialAndComplete(t *testing.T) {
	game := `# CLI Quest — SDD Progress Ledger
Task 1: complete (commits ...)
Task 2: in-progress (impl ...)
Task 2: complete (commits ...)
Task 3: complete (review Approved)`
	got := ParseProgress(game)
	// "Task 2" appears twice; latest state wins → complete. Distinct tasks: 1,2,3 all complete.
	if got.Total != 3 || got.Complete != 3 {
		t.Fatalf("game: got total=%d complete=%d, want 3/3", got.Total, got.Complete)
	}
	if got.AllComplete {
		t.Fatalf("game: AllComplete should be false without an explicit marker")
	}

	air := `# SDD progress
- Task 1 (x): complete (...)
- Task 2 (y): in-progress
ALL TASKS COMPLETE. HEAD=ff17c76.
Final whole-branch review: Ready to merge = YES.`
	g2 := ParseProgress(air)
	if !g2.AllComplete {
		t.Fatalf("air: AllComplete should be true (explicit marker)")
	}
	if !g2.ReadyToMerge {
		t.Fatalf("air: ReadyToMerge should be true")
	}
}

func TestParseProgress_Empty(t *testing.T) {
	got := ParseProgress("# nothing here\n(pending)")
	if got.Total != 0 || got.Complete != 0 || got.AllComplete {
		t.Fatalf("empty: got %+v", got)
	}
}

func TestParseProgress_RealLedgerVariants(t *testing.T) {
	text := `# Progress
- [x] Task 1: parser implementation — complete
- Task 2: test coverage — complete
- Task 3: final review — in-progress
`
	got := ParseProgress(text)
	if got.Total != 3 || got.Complete != 2 {
		t.Fatalf("got total=%d complete=%d, want 3/2", got.Total, got.Complete)
	}
}

func TestParseProgress_ExtractsTaskRows(t *testing.T) {
	in := "" +
		"- [x] Task 1: PTY lifecycle — complete\n" +
		"- [ ] Task 2: batch API — pending\n" +
		"Task 3: in-progress\n" +
		"- [ ] Task 2: batch API — in-progress\n"

	got := ParseProgress(in)

	want := []model.Task{
		{Number: 1, Title: "PTY lifecycle", State: "complete"},
		{Number: 2, Title: "batch API", State: "in-progress"},
		{Number: 3, Title: "", State: "in-progress"},
	}
	if len(got.Tasks) != len(want) {
		t.Fatalf("got %d tasks, want %d: %+v", len(got.Tasks), len(want), got.Tasks)
	}
	for i := range want {
		if got.Tasks[i] != want[i] {
			t.Errorf("task %d: got %+v, want %+v", i, got.Tasks[i], want[i])
		}
	}
	if got.Total != 3 || got.Complete != 1 {
		t.Errorf("Total=%d Complete=%d, want 3 1", got.Total, got.Complete)
	}
}

func TestParseProgress_TaskRowsAreCappedAt200(t *testing.T) {
	var b strings.Builder
	for i := 1; i <= 250; i++ {
		fmt.Fprintf(&b, "- [ ] Task %d: work — pending\n", i)
	}
	got := ParseProgress(b.String())
	if len(got.Tasks) != 200 {
		t.Errorf("got %d tasks, want the cap of 200", len(got.Tasks))
	}
	if !got.TasksTruncated {
		t.Error("want TasksTruncated when the cap is hit")
	}
	if got.Total != 250 {
		t.Errorf("Total=%d, want the real count 250 even when rows are capped", got.Total)
	}
}

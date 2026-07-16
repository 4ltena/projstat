package scan

import "testing"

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

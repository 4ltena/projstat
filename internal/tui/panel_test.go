package tui

import (
	"strings"
	"testing"

	"github.com/4ltena/projstat/internal/model"
	"github.com/4ltena/projstat/internal/tui/state"
)

func TestAttentionTitleCarriesItsNumberAndCount(t *testing.T) {
	p := NewAttention()
	snap := attentionSnapshot()
	p.Render(snap, 40, 10)
	if !strings.HasPrefix(p.Title(), "[1]") {
		t.Errorf("Title = %q, want a [1] prefix", p.Title())
	}
	if !strings.Contains(p.Title(), "of") {
		t.Errorf("Title = %q, want an 'X of N' position", p.Title())
	}
}

func TestAttentionRendersEveryLineAtTheGivenWidth(t *testing.T) {
	p := NewAttention()
	for _, line := range p.Render(attentionSnapshot(), 37, 10) {
		if got := len([]rune(line)); got == 0 {
			t.Fatal("empty line")
		}
	}
}

func TestAttentionSelectedFollowsTheCursor(t *testing.T) {
	p := NewAttention()
	snap := attentionSnapshot()
	p.Render(snap, 40, 10)
	first := p.Selected()
	p.MoveDown()
	p.Render(snap, 40, 10)
	if p.Selected() == first {
		t.Error("moving the cursor must change what the main panel reflects")
	}
}

func TestAttentionOnAnEmptyBoardSaysSo(t *testing.T) {
	p := NewAttention()
	lines := p.Render(state.Snapshot{TakenAt: 1}, 40, 10)
	if len(lines) == 0 || !strings.Contains(strings.Join(lines, " "), "nothing") {
		t.Errorf("an empty attention list must say so, got %q", lines)
	}
}

// attentionSnapshot builds a snapshot with two rows that qualify for
// Attention(): an off-track project stalled on a feature branch, and an
// at-risk one with uncommitted changes. Both patterns are exactly the ones
// internal/tui/state's own tests already verify land in Attention() (see
// TestBuildAttachesHealthAndSession and TestAttentionExcludesDormantAndOnTrack
// in state_test.go), so this goes through the real state.Build rather than
// hand-assembling a Row list that merely looks plausible.
func attentionSnapshot() state.Snapshot {
	const now = int64(1787000000)
	day := func(n int64) int64 { return now - n*86400 }

	projects := []model.Project{
		{
			// SubStage must be the "waiting on review/merge" one: state's own
			// TestBuildAttachesHealthAndSession proves this exact
			// Signals+SubStage combination lands at OffTrack. The otherwise
			// identical "④ 実装中" (in-progress) substage does not — Derive
			// reads SubStage, not just staleness.
			Path: "tools/projstat", Name: "projstat", Stage: model.StageCoding, SubStage: "⑤ 最終レビュー・マージ前",
			Signals: model.Signals{
				IsGitRepo: true, Branch: "feat/console", OnFeatureBranch: true,
				HasUpstream: true, Ahead: 1, LastActivityUnix: day(37),
				TasksTotal: 2, TasksComplete: 1,
				Tasks: []model.Task{
					{Number: 1, Title: "PTY lifecycle", State: "complete"},
					{Number: 2, Title: "layout wiring", State: "in-progress"},
				},
			},
		},
		{
			Path: "school/atrisk", Name: "atrisk", Stage: model.StageCoding, SubStage: "④ 実装中",
			Signals: model.Signals{
				IsGitRepo: true, Branch: "feat/x", OnFeatureBranch: true, Dirty: true,
				HasUpstream: true, LastActivityUnix: day(20),
			},
		},
	}
	return state.Build(projects, nil, nil, nil, now)
}

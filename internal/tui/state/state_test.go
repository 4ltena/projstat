package state

import (
	"testing"

	"github.com/4ltena/projstat/internal/health"
	"github.com/4ltena/projstat/internal/model"
	"github.com/4ltena/projstat/internal/session"
)

const now = int64(1787000000)

func day(n int64) int64 { return now - n*86400 }

func project(path string, s model.Signals, sub string) model.Project {
	return model.Project{Path: path, Name: path, Stage: model.StageCoding, SubStage: sub, Signals: s}
}

func TestBuildAttachesHealthAndSession(t *testing.T) {
	projects := []model.Project{
		project("tools/projstat", model.Signals{
			IsGitRepo: true, Branch: "feat/console", OnFeatureBranch: true,
			HasUpstream: true, Ahead: 1, LastActivityUnix: day(37),
		}, "⑤ 最終レビュー・マージ前"),
	}
	sessions := map[string][]session.Session{
		"tools/projstat": {{SID: "s1", CWD: "/root/tools/projstat", Status: session.Blocked}},
	}

	snap := Build(projects, sessions, nil, nil, now)

	if len(snap.Rows) != 1 {
		t.Fatalf("got %d rows, want 1", len(snap.Rows))
	}
	r := snap.Rows[0]
	if r.Health.Level != health.OffTrack {
		t.Errorf("Health = %v, want off-track", r.Health.Level)
	}
	if len(r.Health.Reasons) == 0 {
		t.Error("want a reason attached")
	}
}

func TestAttentionExcludesDormantAndOnTrack(t *testing.T) {
	projects := []model.Project{
		project("a/dormant", model.Signals{
			IsGitRepo: true, Branch: "main", HasUpstream: true, LastActivityUnix: day(400),
		}, "④ 実装中"),
		project("b/ontrack", model.Signals{
			IsGitRepo: true, Branch: "main", HasUpstream: true, LastActivityUnix: day(1),
		}, "④ 実装中"),
		project("c/atrisk", model.Signals{
			IsGitRepo: true, Branch: "feat/x", OnFeatureBranch: true, Dirty: true,
			HasUpstream: true, LastActivityUnix: day(20),
		}, "④ 実装中"),
	}

	got := Build(projects, nil, nil, nil, now).Attention()
	if len(got) != 1 || got[0].Path != "c/atrisk" {
		t.Errorf("Attention = %+v, want only c/atrisk", paths(got))
	}
}

func TestAttentionHidesSnoozedRows(t *testing.T) {
	projects := []model.Project{
		project("c/atrisk", model.Signals{
			IsGitRepo: true, Branch: "feat/x", OnFeatureBranch: true, Dirty: true,
			HasUpstream: true, LastActivityUnix: day(20),
		}, "④ 実装中"),
	}
	annots := map[string]model.Annotation{"c/atrisk": {SnoozeUntil: now + 3600}}

	if got := Build(projects, nil, nil, annots, now).Attention(); len(got) != 0 {
		t.Errorf("Attention = %+v, want empty while snoozed", paths(got))
	}
}

func TestAttentionReturnsSnoozedRowsAfterExpiry(t *testing.T) {
	projects := []model.Project{
		project("c/atrisk", model.Signals{
			IsGitRepo: true, Branch: "feat/x", OnFeatureBranch: true, Dirty: true,
			HasUpstream: true, LastActivityUnix: day(20),
		}, "④ 実装中"),
	}
	annots := map[string]model.Annotation{"c/atrisk": {SnoozeUntil: now - 1}}

	if got := Build(projects, nil, nil, annots, now).Attention(); len(got) != 1 {
		t.Errorf("Attention = %+v, want the row back once the snooze expired", paths(got))
	}
}

func TestActiveHidesProjectsNothingIsKnownAbout(t *testing.T) {
	// Measured on the real board: 21 of 87 projects are neither a git repo nor
	// keep a current-state document. Left in, they were most of the list.
	projects := []model.Project{
		project("experiments/TEST", model.Signals{}, "④ 実装中"),
		project("tools/live", model.Signals{
			IsGitRepo: true, Branch: "main", HasUpstream: true, LastActivityUnix: day(1),
		}, "④ 実装中"),
	}
	got := Build(projects, nil, nil, nil, now).Active()
	if len(got) != 1 || got[0].Path != "tools/live" {
		t.Errorf("Active = %+v, want only the project with evidence", paths(got))
	}
}

func TestAttentionListsNeverPushedWorkEvenWhenDormant(t *testing.T) {
	// Measured on the real board: 8 of 87 projects sit at Dormant holding 5+
	// commits that exist on no remote. They must still surface.
	projects := []model.Project{
		project("tools/AIRouter", model.Signals{
			IsGitRepo: true, Branch: "main", HasUpstream: false,
			CommitCount: 213, LastActivityUnix: day(41),
		}, "④ 実装中"),
	}
	snap := Build(projects, nil, nil, nil, now)
	if snap.Rows[0].Health.Level != health.Dormant {
		t.Fatalf("precondition: want Dormant, got %v", snap.Rows[0].Health.Level)
	}
	if got := snap.Attention(); len(got) != 1 {
		t.Errorf("Attention = %+v, want the never-pushed row despite Dormant", paths(got))
	}
}

func TestAttentionIgnoresNeverPushedBelowTheCommitFloor(t *testing.T) {
	projects := []model.Project{
		project("scratch/tiny", model.Signals{
			IsGitRepo: true, Branch: "main", HasUpstream: false,
			CommitCount: 1, LastActivityUnix: day(41),
		}, "④ 実装中"),
	}
	if got := Build(projects, nil, nil, nil, now).Attention(); len(got) != 0 {
		t.Errorf("Attention = %+v, want empty for a one-commit scratch repo", paths(got))
	}
}

func TestAttentionListsUnregisteredProjects(t *testing.T) {
	snap := Build(nil, nil, []string{"products/ideaflow"}, nil, now)
	got := snap.Attention()
	if len(got) != 1 || got[0].Path != "products/ideaflow" || !got[0].Unregistered {
		t.Errorf("Attention = %+v, want the unregistered project", got)
	}
}

func TestAttentionOrdersByPriorityThenSeverity(t *testing.T) {
	projects := []model.Project{
		project("a/offtrack", model.Signals{
			IsGitRepo: true, Branch: "main", HasUpstream: false,
			CommitCount: 40, LastActivityUnix: day(3),
		}, "④ 実装中"),
		project("b/atrisk", model.Signals{
			IsGitRepo: true, Branch: "feat/x", OnFeatureBranch: true, Dirty: true,
			HasUpstream: true, LastActivityUnix: day(20),
		}, "④ 実装中"),
	}
	annots := map[string]model.Annotation{"b/atrisk": {Priority: 3}}

	got := Build(projects, nil, nil, annots, now).Attention()
	if len(got) != 2 || got[0].Path != "b/atrisk" {
		t.Errorf("order = %v, want an explicit priority to outrank severity", paths(got))
	}
}

// TestAttentionOrdersPinnedAboveThePriorityTier covers SortRows's top tier,
// which nothing else in the suite exercises: Pinned must outrank an explicit
// Priority, not just the severity tier below it.
func TestAttentionOrdersPinnedAboveThePriorityTier(t *testing.T) {
	projects := []model.Project{
		project("a/offtrack", model.Signals{
			IsGitRepo: true, Branch: "main", HasUpstream: false,
			CommitCount: 40, LastActivityUnix: day(3),
		}, "④ 実装中"),
		project("b/atrisk", model.Signals{
			IsGitRepo: true, Branch: "feat/x", OnFeatureBranch: true, Dirty: true,
			HasUpstream: true, LastActivityUnix: day(20),
		}, "④ 実装中"),
	}
	annots := map[string]model.Annotation{
		"a/offtrack": {Priority: 3},
		"b/atrisk":   {Pinned: true},
	}

	got := Build(projects, nil, nil, annots, now).Attention()
	if len(got) != 2 || got[0].Path != "b/atrisk" {
		t.Errorf("order = %v, want the pinned low-priority row to outrank the unpinned high-priority row", paths(got))
	}
}

func TestBuildPicksMostUrgentSessionAndNilForNone(t *testing.T) {
	projects := []model.Project{
		project("a/multi", model.Signals{IsGitRepo: true, Branch: "main"}, "④ 実装中"),
		project("b/none", model.Signals{IsGitRepo: true, Branch: "main"}, "④ 実装中"),
	}
	sessions := map[string][]session.Session{
		"a/multi": {
			{SID: "idle", Status: session.Idle, LastEventTS: now},
			{SID: "blocked", Status: session.Blocked, LastEventTS: now - 10},
		},
	}

	rows := Build(projects, sessions, nil, nil, now).Rows

	var multi, none Row
	for _, r := range rows {
		switch r.Path {
		case "a/multi":
			multi = r
		case "b/none":
			none = r
		}
	}
	if multi.Session == nil || multi.Session.SID != "blocked" {
		t.Errorf("a/multi.Session = %+v, want the blocked (more urgent) session, not the idle one", multi.Session)
	}
	if none.Session != nil {
		t.Errorf("b/none.Session = %+v, want nil for a project with no sessions", none.Session)
	}
}

func TestBuildAttachesSessionsAlreadyResolvedByTheCaller(t *testing.T) {
	// state has no opinion about how a session's cwd maps onto a project —
	// that resolution is config.ResolveProject's job (worktree- and
	// symlink-aware). This session's cwd shares no suffix at all with the
	// project's path; it is attached purely because the caller already
	// resolved it and keyed the map by the project's path.
	projects := []model.Project{
		project("tools/projstat", model.Signals{IsGitRepo: true, Branch: "main"}, "④ 実装中"),
	}
	sessions := map[string][]session.Session{
		"tools/projstat": {
			{SID: "s1", CWD: "/root/tools/projstat/.claude/worktrees/tui-dashboard", Status: session.Blocked},
		},
	}

	rows := Build(projects, sessions, nil, nil, now).Rows
	if len(rows) != 1 || rows[0].Session == nil || rows[0].Session.SID != "s1" {
		t.Errorf("Rows = %+v, want the worktree session attached via the caller's resolution", rows)
	}
}

func paths(rows []Row) []string {
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.Path)
	}
	return out
}

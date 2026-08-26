// Package state is the single value the UI draws from.
//
// It exists so rendering can be a pure function of data. Nothing in this
// package imports tview, and nothing in it performs I/O.
package state

import (
	"sort"

	"github.com/4ltena/projstat/internal/health"
	"github.com/4ltena/projstat/internal/model"
	"github.com/4ltena/projstat/internal/session"
)

// Row is one project as the board sees it.
type Row struct {
	Path         string
	Name         string
	Category     string
	Stage        model.Stage
	SubStage     string
	Signals      model.Signals
	Health       health.Health
	Session      *session.Session // nil when nothing is open
	Annotation   model.Annotation
	Unregistered bool // discovered but absent from projects.toml
}

// Snapshot is everything one frame draws from.
type Snapshot struct {
	Rows     []Row
	Sessions []session.Session
	TakenAt  int64
}

// Build assembles a snapshot. now is passed rather than read so every frame is
// reproducible in a test.
//
// sessions is keyed by project path, already resolved by the caller. state
// has no opinion about how a session's cwd maps onto a project — that
// resolution belongs to internal/config.ResolveProject, which walks worktrees
// and resolves symlinks and checks path-segment boundaries so "foo" never
// matches "foobar". state cannot do that itself without importing config, and
// a naive cwd-suffix match here would silently miss every worktree session
// (a native worktree's cwd is <project>/.claude/worktrees/<name>, which does
// not end in the project's own path).
func Build(projects []model.Project, sessions map[string][]session.Session, unregistered []string,
	annots map[string]model.Annotation, now int64) Snapshot {

	snap := Snapshot{TakenAt: now}
	// Sessions carries every live session regardless of project, for a
	// Sessions panel that lists all of them; Rows only carries the one that
	// best represents each project (see mostUrgent).
	for _, list := range sessions {
		snap.Sessions = append(snap.Sessions, list...)
	}
	sortSessions(snap.Sessions)

	for _, p := range projects {
		r := Row{
			Path: p.Path, Name: p.Name, Category: p.Category,
			Stage: p.Stage, SubStage: p.SubStage, Signals: p.Signals,
			Annotation: annots[p.Path],
		}
		r.Session = mostUrgent(sessions[p.Path])
		st := session.Status("")
		if r.Session != nil {
			st = r.Session.Status
		}
		r.Health = health.Derive(health.Input{
			Signals: p.Signals, SubStage: p.SubStage, SessionStatus: st,
		}, now)
		snap.Rows = append(snap.Rows, r)
	}

	for _, path := range unregistered {
		snap.Rows = append(snap.Rows, Row{
			Path: path, Name: path, Unregistered: true,
			Annotation: annots[path],
			Health:     health.Health{Level: health.Unknown},
		})
	}
	return snap
}

// mostUrgent picks the session that best represents a project with more than
// one open session (this user routinely runs several concurrently, and more
// than one can land in the same project), using the same ranking sessions is
// sorted by: session.Urgency, then most recently active. Returns nil for a
// project with no sessions.
func mostUrgent(sessions []session.Session) *session.Session {
	if len(sessions) == 0 {
		return nil
	}
	best := 0
	for i := 1; i < len(sessions); i++ {
		if sessionLess(sessions[i], sessions[best]) {
			best = i
		}
	}
	return &sessions[best]
}

// sortSessions orders a flat session list the same way internal/session's own
// Derive sorts its output: most urgent status first, then most recently
// active, with SID as a final tiebreaker so the order is fully deterministic
// (Derive never needs one because it sorts events by SID's original arrival
// order first; grouping and re-flattening a map here loses that).
func sortSessions(sessions []session.Session) {
	sort.SliceStable(sessions, func(i, j int) bool {
		return sessionLess(sessions[i], sessions[j])
	})
}

// sessionLess reports whether a ranks ahead of b: lower session.Urgency
// first, then more recent LastEventTS, then SID as a final, arbitrary but
// stable tiebreaker.
func sessionLess(a, b session.Session) bool {
	ua, ub := session.Urgency(a.Status), session.Urgency(b.Status)
	if ua != ub {
		return ua < ub
	}
	if a.LastEventTS != b.LastEventTS {
		return a.LastEventTS > b.LastEventTS
	}
	return a.SID < b.SID
}

// Attention is what the board opens on. It has three independent sources, and
// they are deliberately not collapsed into one score.
//
// Health answers "should I worry about how this project is going". Being
// unregistered answers "is this even on the board". The third asks a durability
// question instead: measured over 87 real projects, 8 sit at Dormant while
// holding five or more commits that exist on no remote — tools/AIRouter alone
// has 213. Teaching health to catch those would have pushed them into OffTrack
// on staleness and re-inflated the severe bucket that was just rebalanced.
//
// Dormant and OnTrack rows are otherwise absent.
func (s Snapshot) Attention() []Row {
	var out []Row
	for _, r := range s.Rows {
		if r.Annotation.Snoozed(s.TakenAt) {
			continue
		}
		if r.Unregistered ||
			r.Health.Level == health.AtRisk || r.Health.Level == health.OffTrack ||
			neverPushed(r.Signals) {
			out = append(out, r)
		}
	}
	SortRows(out)
	return out
}

// neverPushed reports work that exists on this machine and nowhere else,
// whatever health thinks of the project.
func neverPushed(sig model.Signals) bool {
	return sig.IsGitRepo && !sig.HasUpstream && sig.CommitCount >= health.NeverPushedCommits
}

// Active hides what is parked, what is finished, and what nothing is known
// about. It is the default project list.
//
// Unknown is excluded for the same reason as Dormant, measured the same way:
// it means the project is neither a git repository nor keeps a current-state
// document, so there is no evidence about it at all. On the real board that is
// 21 of 87 projects, and leaving them in made them three-fifths of a list
// whose whole job is to say what is being worked on. They are still reachable
// with the all-projects toggle.
func (s Snapshot) Active() []Row {
	var out []Row
	for _, r := range s.Rows {
		if r.Health.Level == health.Dormant || r.Health.Level == health.Unknown ||
			r.Stage == model.StageDone {
			continue
		}
		out = append(out, r)
	}
	SortRowsByRecency(out)
	return out
}

// SortRows puts pinned first, then explicit priority, then severity, then the
// most recently touched. An operator's explicit priority outranks anything
// derived: they know something the signals do not.
//
// This is Attention()'s ranking, not Active()'s (see SortRowsByRecency):
// severity is the entire reason a triage list exists. Exported so a caller
// building its own view over Snapshot.Rows — health_cmd.go's -all, which
// shows every row rather than Attention's or Active's filtered subset — can
// rank it the same way Attention does, without maintaining a second copy of
// a rule that encodes real decisions (pinned above priority, priority above
// derived severity) and would drift from this one.
func SortRows(rows []Row) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.Annotation.Pinned != b.Annotation.Pinned {
			return a.Annotation.Pinned
		}
		if a.Annotation.Priority != b.Annotation.Priority {
			return a.Annotation.Priority > b.Annotation.Priority
		}
		if a.Health.Level != b.Health.Level {
			return severity(a.Health.Level) > severity(b.Health.Level)
		}
		return a.Signals.LastActivityUnix > b.Signals.LastActivityUnix
	})
}

// SortRowsByRecency puts pinned first, then explicit priority, then the most
// recently touched — no severity tier. This is Active()'s ranking: severity
// is Attention's whole point, and for the two lists' overlapping members,
// ranking Active by severity too just repeats Attention's own order in a
// second panel. The user's own PROGRESS.md already orders both its "worked
// on recently" and "all projects" tables by 最終コミット順 (recency), never
// severity — this matches that convention rather than inventing a new one.
func SortRowsByRecency(rows []Row) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.Annotation.Pinned != b.Annotation.Pinned {
			return a.Annotation.Pinned
		}
		if a.Annotation.Priority != b.Annotation.Priority {
			return a.Annotation.Priority > b.Annotation.Priority
		}
		return a.Signals.LastActivityUnix > b.Signals.LastActivityUnix
	})
}

func severity(l health.Level) int {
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

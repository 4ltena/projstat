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
func Build(projects []model.Project, sessions []session.Session, unregistered []string,
	annots map[string]model.Annotation, now int64) Snapshot {

	byCWD := map[string]*session.Session{}
	for i := range sessions {
		byCWD[sessions[i].CWD] = &sessions[i]
	}

	snap := Snapshot{Sessions: sessions, TakenAt: now}
	for _, p := range projects {
		r := Row{
			Path: p.Path, Name: p.Name, Category: p.Category,
			Stage: p.Stage, SubStage: p.SubStage, Signals: p.Signals,
			Annotation: annots[p.Path],
		}
		r.Session = sessionFor(byCWD, p.Path)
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

// sessionFor matches a live session to a project by the tail of its cwd. The
// board's paths are root-relative; a session reports an absolute cwd.
func sessionFor(byCWD map[string]*session.Session, projectPath string) *session.Session {
	for cwd, s := range byCWD {
		if len(cwd) >= len(projectPath) && cwd[len(cwd)-len(projectPath):] == projectPath {
			return s
		}
	}
	return nil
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
	sortRows(out)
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
	sortRows(out)
	return out
}

// sortRows puts pinned first, then explicit priority, then severity, then the
// most recently touched. An operator's explicit priority outranks anything
// derived: they know something the signals do not.
func sortRows(rows []Row) {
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

// Package health answers "should I worry about this project", which is a
// different question from "what stage is it at".
//
// Derive is a pure function. It never touches the filesystem, and it never
// writes Stage or SubStage: the scan layer alone owns those.
package health

import (
	"fmt"

	"github.com/4ltena/projstat/internal/classify"
	"github.com/4ltena/projstat/internal/model"
	"github.com/4ltena/projstat/internal/session"
)

// Thresholds. They live together because they are tuned together, and the
// tests read them from here rather than repeating the numbers.
const (
	// InFlightSeconds is how long a project can go untouched before it stops
	// counting as work in flight. Past this, and with nothing else pending, a
	// project is parked rather than at risk.
	InFlightSeconds = 21 * 86400

	// ReviewStalledSeconds is how long a project may sit at the review
	// sub-stage before the merge decision itself is the problem.
	ReviewStalledSeconds = 30 * 86400

	// DirtyFeatureStaleSeconds bounds an abandoned feature branch with
	// uncommitted work on it.
	DirtyFeatureStaleSeconds = 14 * 86400

	// DocStaleSeconds is how old a current-state document may get while the
	// project is still in flight.
	DocStaleSeconds = 21 * 86400

	// AheadOffTrack is the unpushed-commit count at which losing the machine
	// means losing real work.
	AheadOffTrack = 10

	// NeverPushedCommits is how much history a repository may accumulate with
	// no upstream at all before that is the finding.
	NeverPushedCommits = 5

	// NeverPushedStaleSeconds is how long a never-pushed branch may sit idle
	// before the missing push is an emergency rather than work in progress.
	// It matches ReviewStalledSeconds: both answer "how long may this state
	// hold before the state itself is the finding".
	NeverPushedStaleSeconds = 30 * 86400
)

// Level is the health of one project.
type Level int

const (
	Unknown Level = iota
	Dormant
	OnTrack
	AtRisk
	OffTrack
)

func (l Level) String() string {
	switch l {
	case Dormant:
		return "dormant"
	case OnTrack:
		return "on-track"
	case AtRisk:
		return "at-risk"
	case OffTrack:
		return "off-track"
	default:
		return "unknown"
	}
}

func (l Level) MarshalText() ([]byte, error) { return []byte(l.String()), nil }

// Input is everything Derive is allowed to look at.
type Input struct {
	Signals       model.Signals
	SubStage      string         // model.Project.SubStage
	SessionStatus session.Status // empty when no session is open
	DocNotUpdated bool           // the Stop hook saw work land without a doc update
}

// Health is a level and why.
type Health struct {
	Level   Level    `json:"level"`
	Reasons []string `json:"reasons,omitempty"`
}

// Derive decides in two stages.
//
// The first stage asks whether work is in flight at all. This matters more
// than it looks: on a board of ~100 personal projects, most were last touched
// months ago, and almost every git-managed one has uncommitted changes. A rule
// keyed on staleness or dirtiness alone flags nearly everything, and a board
// that flags everything gets ignored within days.
//
// The second stage runs only on what is in flight, top-down, first match wins.
func Derive(in Input, nowUnix int64) Health {
	s := in.Signals

	if !s.IsGitRepo && s.Doc.Source == "" {
		return Health{Level: Unknown}
	}

	if !inFlight(in, nowUnix) {
		return Health{Level: Dormant}
	}

	idle := nowUnix - s.LastActivityUnix

	switch {
	case in.SessionStatus == session.Failed:
		return risky(OffTrack, "the last turn died on an API error")

	case in.SubStage == classify.SubReview && idle >= ReviewStalledSeconds:
		return risky(OffTrack, fmt.Sprintf("waiting on a merge decision for %d days", idle/86400))

	case s.HasUpstream && s.Ahead >= AheadOffTrack:
		return risky(OffTrack, fmt.Sprintf("%d commits not pushed", s.Ahead))

	case !s.HasUpstream && s.CommitCount >= NeverPushedCommits && idle >= NeverPushedStaleSeconds:
		return risky(OffTrack, fmt.Sprintf("%s has no upstream and has been idle %d days", s.Branch, idle/86400))

	case !s.HasUpstream && s.CommitCount >= NeverPushedCommits:
		return risky(AtRisk, fmt.Sprintf("%s has no upstream", s.Branch))

	case in.SessionStatus == session.Blocked:
		return risky(AtRisk, "a session is waiting on a human")

	case s.Dirty && s.OnFeatureBranch && idle >= DirtyFeatureStaleSeconds:
		return risky(AtRisk, fmt.Sprintf("uncommitted work on %s for %d days", s.Branch, idle/86400))

	case s.Doc.UpdatedUnix > 0 && nowUnix-s.Doc.UpdatedUnix >= DocStaleSeconds:
		return risky(AtRisk, fmt.Sprintf("%s is %d days old", s.Doc.Source, (nowUnix-s.Doc.UpdatedUnix)/86400))

	case in.DocNotUpdated:
		return risky(AtRisk, "work landed without updating the current-state document")

	default:
		return Health{Level: OnTrack}
	}
}

// inFlight reports whether anything about this project is still moving or
// still owed. Anything else is parked, and parked is not a finding.
func inFlight(in Input, nowUnix int64) bool {
	s := in.Signals
	switch {
	case in.SessionStatus != "":
		return true
	case s.HasUpstream && s.Ahead > 0:
		return true
	case s.OnFeatureBranch:
		return true
	case s.TasksTotal > s.TasksComplete:
		return true
	case s.LastActivityUnix > 0 && nowUnix-s.LastActivityUnix < InFlightSeconds:
		return true
	default:
		return false
	}
}

func risky(l Level, reason string) Health {
	return Health{Level: l, Reasons: []string{reason}}
}

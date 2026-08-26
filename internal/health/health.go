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
// The second stage runs only on what is in flight, and evaluates every rule
// below rather than stopping at the first match: the Level comes from the
// first rule that matches, but every rule that matches — including ones
// after that first — contributes a reason. The adopted verdict's reason
// always comes first; the rest follow in rule order.
//
// All OffTrack rules are checked before all AtRisk rules. Within AtRisk, the
// never-pushed rule is checked last: unlike every rule above it, "no
// upstream" stays equally true no matter how recently the project was
// touched, so as a "right now" signal it is the least urgent — a session
// waiting on a human, or uncommitted work about to be lost, needs attention
// this minute in a way a durability fact does not.
func Derive(in Input, nowUnix int64) Health {
	s := in.Signals

	if !s.IsGitRepo && s.Doc.Source == "" {
		return Health{Level: Unknown}
	}

	if !inFlight(in, nowUnix) {
		return Health{Level: Dormant}
	}

	idle := nowUnix - s.LastActivityUnix

	rules := []struct {
		level  Level
		match  bool
		reason string
	}{
		// OffTrack: something is actively going wrong.
		{OffTrack, in.SessionStatus == session.Failed,
			"the last turn died on an API error"},
		{OffTrack, in.SubStage == classify.SubReview && idle >= ReviewStalledSeconds,
			fmt.Sprintf("waiting on a merge decision for %d days", idle/86400)},
		{OffTrack, s.HasUpstream && s.Ahead >= AheadOffTrack,
			fmt.Sprintf("%d commits not pushed", s.Ahead)},
		{OffTrack, !s.HasUpstream && s.CommitCount >= NeverPushedCommits && idle >= NeverPushedStaleSeconds,
			fmt.Sprintf("%s has no upstream and has been idle %d days", s.Branch, idle/86400)},

		// AtRisk: worth a look, not yet an emergency.
		{AtRisk, in.SessionStatus == session.Blocked,
			"a session is waiting on a human"},
		{AtRisk, s.Dirty && s.OnFeatureBranch && idle >= DirtyFeatureStaleSeconds,
			fmt.Sprintf("uncommitted work on %s for %d days", s.Branch, idle/86400)},
		{AtRisk, s.Doc.UpdatedUnix > 0 && nowUnix-s.Doc.UpdatedUnix >= DocStaleSeconds,
			fmt.Sprintf("%s is %d days old", s.Doc.Source, (nowUnix-s.Doc.UpdatedUnix)/86400)},
		{AtRisk, in.DocNotUpdated,
			"work landed without updating the current-state document"},
		{AtRisk, s.HasUpstream && s.DivergenceUnknown,
			fmt.Sprintf("%s's upstream ref is gone; divergence from it is unknown", s.Branch)},
		// Never-pushed goes last among AtRisk rules — see the comment above.
		{AtRisk, !s.HasUpstream && s.CommitCount >= NeverPushedCommits,
			fmt.Sprintf("%s has no upstream", s.Branch)},
	}

	var level Level
	var reasons []string
	for _, r := range rules {
		if !r.match {
			continue
		}
		if len(reasons) == 0 {
			level = r.level
		}
		reasons = append(reasons, r.reason)
	}
	if len(reasons) == 0 {
		return Health{Level: OnTrack}
	}
	return Health{Level: level, Reasons: reasons}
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

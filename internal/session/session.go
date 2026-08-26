// Package session folds the event log into the current state of each Claude
// Code session.
//
// State is derived at read time, never written at event time. Stop does not
// fire on an Esc interrupt, StopFailure replaces it on an API error, and a
// blocking Stop hook can make it fire several times for one turn. A write-time
// state machine sticks on "running" in every one of those cases. Folding the
// whole log on each read degrades a missing terminator into slightly stale
// output instead of a wrong answer.
package session

import (
	"sort"

	"github.com/4ltena/projstat/internal/event"
)

type Status string

const (
	Blocked Status = "blocked" // waiting on a human: permission, input
	Failed  Status = "failed"  // the turn died on an API error
	Waiting Status = "waiting" // Claude stopped; it is the human's move
	Running Status = "running" // Claude is working
	Idle    Status = "idle"    // open, but nothing in flight
	Unknown Status = "unknown" // a turn opened and never terminated
)

// StaleSeconds is how long a silent running turn may stay running. Tool calls
// are excluded from this: a 30-minute test run is not a stalled session.
const StaleSeconds = 900

// GCSeconds is when an untouched session leaves the board entirely.
const GCSeconds = 12 * 3600

// Session is one Claude Code session's current state.
type Session struct {
	SID         string `json:"sid"`
	CWD         string `json:"cwd"`
	Branch      string `json:"branch,omitempty"`
	Status      Status `json:"status"`
	BlockedOn   string `json:"blockedOn,omitempty"`
	Since       int64  `json:"since"`
	LastEventTS int64  `json:"lastEventTs"`
	TurnSeconds int64  `json:"turnSeconds,omitempty"`
}

type acc struct {
	Session
	// turnStart is the timestamp of the prompt that opened the current turn, or
	// 0 if no turn is closable. It stays set across a Stop on purpose: a
	// blocking Stop hook fires Stop more than once for one prompt, and each one
	// must be able to re-measure the turn from the same prompt.
	turnStart int64
	turnPID   string
	openTools int
	closed    bool
}

// Derive folds evs into one Session per session id. It does not depend on
// arrival order: events are sorted by timestamp first.
func Derive(evs []event.Event, now int64) []Session {
	sorted := make([]event.Event, len(evs))
	copy(sorted, evs)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].TS < sorted[j].TS })

	byID := map[string]*acc{}
	order := []string{}
	for _, ev := range sorted {
		a := byID[ev.SID]
		if a == nil {
			a = &acc{Session: Session{SID: ev.SID, Status: Idle}}
			byID[ev.SID] = a
			order = append(order, ev.SID)
		}
		a.CWD = ev.CWD
		if ev.Br != "" {
			a.Branch = ev.Br
		}
		if ev.TS > a.LastEventTS {
			a.LastEventTS = ev.TS
		}
		apply(a, ev)
	}

	out := make([]Session, 0, len(order))
	for _, id := range order {
		a := byID[id]
		if a.closed {
			continue
		}
		if now-a.LastEventTS > GCSeconds {
			continue
		}
		finish(a, now)
		out = append(out, a.Session)
	}
	sort.SliceStable(out, func(i, j int) bool {
		ui, uj := Urgency(out[i].Status), Urgency(out[j].Status)
		if ui != uj {
			return ui < uj
		}
		return out[i].LastEventTS > out[j].LastEventTS
	})
	return out
}

func apply(a *acc, ev event.Event) {
	switch ev.Ev {
	case event.EvSessionStart:
		// resume / clear / compact all fire mid-life. Only startup begins one.
		if ev.Src == "startup" {
			a.Since = ev.TS
			a.Status = Idle
			a.turnStart, a.turnPID, a.openTools = 0, "", 0
		}
		a.closed = false

	case event.EvUserPromptSubmit:
		a.Status = Running
		a.Since = ev.TS
		a.BlockedOn = ""
		a.turnStart = ev.TS
		a.turnPID = ev.PID
		a.openTools = 0

	case event.EvPreToolUse:
		a.openTools++

	case event.EvPostToolUse:
		if a.openTools > 0 {
			a.openTools--
		}

	case event.EvNotification:
		a.Status = Blocked
		a.BlockedOn = ev.MType
		a.Since = ev.TS

	case event.EvStop:
		// The last Stop for a prompt wins: a blocking Stop hook can fire it more
		// than once, and what the user waited for is the final one. turnStart is
		// therefore left in place, so a repeated Stop re-measures from the same
		// prompt rather than being ignored as a closed turn.
		if a.turnStart > 0 && (a.turnPID == "" || ev.PID == "" || a.turnPID == ev.PID) {
			if d := ev.TS - a.turnStart; d > 0 {
				a.TurnSeconds = d
			}
		}
		a.Status = Waiting
		a.BlockedOn = ""
		a.Since = ev.TS
		a.openTools = 0

	case event.EvStopFailure:
		a.Status = Failed
		a.BlockedOn = ev.Reason
		a.Since = ev.TS
		a.turnStart, a.turnPID, a.openTools = 0, "", 0

	case event.EvSessionEnd:
		// /clear and /resume fire SessionEnd, but the session lives on.
		if ev.Reason == "clear" || ev.Reason == "resume" {
			a.Status = Idle
			a.Since = ev.TS
			a.turnStart, a.turnPID, a.openTools = 0, "", 0
			return
		}
		a.closed = true
	}
}

// finish applies the staleness sweep. A running turn with an open tool call is
// left alone however long it has been quiet.
func finish(a *acc, now int64) {
	if a.Status != Running || a.openTools > 0 {
		return
	}
	if now-a.LastEventTS > StaleSeconds {
		a.Status = Unknown
	}
}

// Urgency ranks a Status for ordering sessions or picking one to represent
// several: lower is more urgent. Exported so other packages that need to rank
// or pick among sessions (e.g. internal/tui/state, choosing one session to
// represent a project with several open) use this ranking rather than
// inventing a second one that could drift from Derive's own sort.
func Urgency(s Status) int {
	switch s {
	case Blocked:
		return 0
	case Failed:
		return 1
	case Waiting:
		return 2
	case Running:
		return 3
	case Idle:
		return 4
	}
	return 5 // Unknown
}

// Package event defines the on-disk event record written by the Claude Code
// hook and read by the dashboard. It is a leaf package: it performs no I/O.
package event

import (
	"encoding/json"
	"unicode/utf8"
)

// SchemaVersion is written into every record so a future reader can migrate.
const SchemaVersion = 1

// MaxLineBytes bounds a serialized record. A single write(2) of a small buffer
// with O_APPEND does not interleave with concurrent appenders on local
// filesystems; keeping lines small is what makes the lock-free store safe.
const MaxLineBytes = 4096

// Hook event names we record.
const (
	EvSessionStart     = "SessionStart"
	EvUserPromptSubmit = "UserPromptSubmit"
	EvPreToolUse       = "PreToolUse"
	EvPostToolUse      = "PostToolUse"
	EvNotification     = "Notification"
	EvStop             = "Stop"
	EvStopFailure      = "StopFailure"
	EvSessionEnd       = "SessionEnd"
)

// Event is the whitelist of what we persist. Conversation-derived data
// (assistant text, prompt text, tool input/output, transcript path) is
// deliberately absent: Claude Code keeps that at 0600 and we must not make a
// weaker derived copy of it.
type Event struct {
	V      int    `json:"v"`
	Ev     string `json:"ev"`
	TS     int64  `json:"ts"`
	SID    string `json:"sid"`
	PID    string `json:"pid,omitempty"`
	CWD    string `json:"cwd"`
	Br     string `json:"br,omitempty"`
	Src    string `json:"src,omitempty"`
	Reason string `json:"reason,omitempty"`
	Tool   string `json:"tool,omitempty"`
	MType  string `json:"mtype,omitempty"`
}

// MaxNameBytes caps the fields the minimal fallback record keeps. It exists so
// the fallback is guaranteed to fit, whatever was handed in.
const MaxNameBytes = 64

// MarshalLine encodes e as JSON with a trailing newline in ONE buffer, so the
// caller can hand it to a single Write. Callers must not encode and newline
// separately: two writes can interleave with a concurrent appender.
//
// Oversize records are truncated field by field rather than rejected. Losing a
// long branch name is acceptable; losing the event is not.
//
// The loop is bounded and every exit clamps its own output. This runs inside the
// hook, and a hook that never returns is worse than one that fails: Claude Code
// waits on it. An earlier version left Ev untrimmed in both shrink() and the
// fallback, so an oversize Ev spun here forever.
func MarshalLine(e Event) ([]byte, error) {
	for i := 0; i < len(shrinkTargets(&e))+2; i++ {
		b, err := json.Marshal(e)
		if err != nil {
			return nil, err
		}
		if len(b)+1 <= MaxLineBytes {
			return append(b, '\n'), nil
		}
		if !shrink(&e, len(b)+1-MaxLineBytes) {
			// Nothing left to shrink. Fall back to a record that cannot be
			// oversize: every remaining field is clamped, Ev included.
			e = Event{
				V:   e.V,
				Ev:  truncate(e.Ev, MaxNameBytes),
				TS:  e.TS,
				SID: truncate(e.SID, MaxNameBytes),
			}
		}
	}
	// Unreachable while the fallback above is clamped, but a hook must not spin
	// even if someone later widens the record.
	b, err := json.Marshal(Event{V: SchemaVersion, Ev: truncate(e.Ev, MaxNameBytes), TS: e.TS})
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

func shrinkTargets(e *Event) []*string {
	return []*string{&e.CWD, &e.Br, &e.Reason, &e.Tool, &e.MType, &e.PID, &e.SID}
}

// shrink trims the longest trimmable field by at least n bytes. It reports
// whether anything was trimmed.
func shrink(e *Event, n int) bool {
	targets := shrinkTargets(e)
	longest := (*string)(nil)
	for _, t := range targets {
		if longest == nil || len(*t) > len(*longest) {
			longest = t
		}
	}
	if longest == nil || len(*longest) == 0 {
		return false
	}
	keep := len(*longest) - n
	if keep < 0 {
		keep = 0
	}
	*longest = truncate(*longest, keep)
	return true
}

// truncate cuts s to at most n bytes without splitting a rune.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

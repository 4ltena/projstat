// Package transcript indexes the on-disk conversation logs written by Claude
// Code and Codex, and maps them onto configured projects.
//
// The index is read-only and lives only in memory. Nothing here is ever written
// back to disk: the hook contract forbids persisting conversation-derived data,
// and reading is a different act from recording.
package transcript

import (
	"strings"
	"time"
)

// Engine names the CLI that produced a transcript.
type Engine string

const (
	EngineClaude Engine = "claude"
	EngineCodex  Engine = "codex"
)

// Session is one conversation on disk.
//
// File is deliberately absent from the JSON: the browser has no need for a
// filesystem path, and handing it one is the first step toward an API that
// reads arbitrary files.
type Session struct {
	Engine    Engine    `json:"engine"`
	ID        string    `json:"id"`  // what `claude --resume` / `codex resume` takes
	Cwd       string    `json:"cwd"` // as recorded inside the transcript
	Title     string    `json:"title"`
	StartedAt time.Time `json:"startedAt"`
	UpdatedAt time.Time `json:"updatedAt"`

	File string `json:"-"`
}

// TitleMax bounds how much of a prompt we surface. The title is conversation
// content; it is shown, never stored.
const TitleMax = 120

const (
	reminderOpen  = "<system-reminder>"
	reminderClose = "</system-reminder>"
)

// clip folds whitespace and truncates to TitleMax runes. It also strips the
// <system-reminder> blocks the harness injects into the user's turn: they are
// not what the human typed, and a title made of them tells you nothing.
func clip(s string) string {
	s = stripReminders(s)
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > TitleMax {
		return string(r[:TitleMax]) + "…"
	}
	return s
}

// stripReminders removes every <system-reminder> block, innermost first.
//
// Pairing each opening tag with the *first* closing tag after it is wrong when
// the blocks nest: the outer open matches the inner close, and the inner body
// plus a bare closing tag survive into the title — leaking exactly the harness
// text this function exists to remove. Collapsing the innermost pair on each
// pass makes nesting depth irrelevant.
//
// An opening tag with no closing tag truncates the rest: the block is
// unterminated, so everything after it is reminder text.
func stripReminders(s string) string {
	for {
		end := strings.Index(s, reminderClose)
		if end < 0 {
			break
		}
		start := strings.LastIndex(s[:end], reminderOpen)
		if start < 0 {
			// A closing tag with no opening tag: drop the tag, keep the text.
			s = s[:end] + s[end+len(reminderClose):]
			continue
		}
		s = s[:start] + s[end+len(reminderClose):]
	}
	if i := strings.Index(s, reminderOpen); i >= 0 {
		return s[:i]
	}
	return s
}

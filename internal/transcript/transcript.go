// Package transcript indexes the on-disk conversation logs written by Claude
// Code and Codex, and maps them onto configured projects.
//
// The index is read-only and lives only in memory. Nothing here is ever written
// back to disk: the hook contract forbids persisting conversation-derived data,
// and reading is a different act from recording.
package transcript

import "time"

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

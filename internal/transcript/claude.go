package transcript

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// claudeHead bounds how far into a transcript we look for the first user
// prompt. The opening records are bookkeeping (last-prompt, mode,
// permission-mode, hook attachments); the prompt itself lands a few lines in.
const claudeHead = 48

type claudeRecord struct {
	Type       string `json:"type"`
	Cwd        string `json:"cwd"`
	Timestamp  string `json:"timestamp"`
	Entrypoint string `json:"entrypoint"`
	Message    struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

// interactiveEntrypoint reports whether a transcript belongs to a conversation a
// human started, as opposed to one the SDK spawned.
//
// This is the Claude-side counterpart of dropping Codex's subagent rollouts, and
// on a real machine it is not a nicety: of 1813 transcripts under one projects
// root, 1507 came from `sdk-py` and `sdk-cli` — hook invocations, review agents,
// task implementers. Left in, they bury the human's own conversations under
// hundreds of rows reading "Review this change for security vulnerabilities".
//
// `isSidechain` is the field that looks like it should say this, and it is
// useless: no transcript on the machine ever sets it true. Subagents get their
// own files and their own session IDs, and the only thing that distinguishes
// them is how the session was entered.
//
// An absent entrypoint keeps the session. Old transcripts predate the field, and
// hiding a human's conversation is the worse failure of the two.
func interactiveEntrypoint(e string) bool {
	switch e {
	case "", "cli", "claude-desktop":
		return true
	default:
		return false
	}
}

// parseClaude reads one ~/.claude/projects/<slug>/<id>.jsonl.
//
// The session ID is the file's basename: that is what `claude --resume` takes.
// The cwd comes from inside the file and never from the directory slug — the
// slug maps "/" to "-" irreversibly, so /x/foo-bar and /x/foo/bar collide.
func parseClaude(path string) (Session, bool) {
	lines, mod, err := head(path, claudeHead)
	if err != nil {
		return Session{}, false
	}

	s := Session{
		Engine:    EngineClaude,
		ID:        strings.TrimSuffix(filepath.Base(path), ".jsonl"),
		UpdatedAt: mod,
		File:      path,
	}
	for _, l := range lines {
		var r claudeRecord
		if json.Unmarshal(l, &r) != nil {
			continue
		}
		if r.Entrypoint != "" && !interactiveEntrypoint(r.Entrypoint) {
			return Session{}, false
		}
		if s.Cwd == "" && r.Cwd != "" {
			s.Cwd = r.Cwd
		}
		if s.StartedAt.IsZero() && r.Timestamp != "" {
			if t, err := time.Parse(time.RFC3339, r.Timestamp); err == nil {
				s.StartedAt = t
			}
		}
		if s.Title == "" && r.Type == "user" {
			s.Title = clip(claudeText(r.Message.Content))
		}
		if s.Cwd != "" && s.Title != "" && !s.StartedAt.IsZero() {
			break
		}
	}
	if s.Cwd == "" {
		return Session{}, false // unmappable
	}
	if s.StartedAt.IsZero() {
		s.StartedAt = mod
	}
	return s, true
}

// claudeText pulls the prompt out of message.content, which is a bare string in
// some records and an array of typed parts in others.
func claudeText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) == nil {
		for _, p := range parts {
			if p.Type == "text" && p.Text != "" {
				return p.Text
			}
		}
	}
	return ""
}

// IsTopLevelTranscript reports whether p is a conversation's own transcript,
// rather than one belonging to an agent that conversation spawned.
//
// The layout is `<projects>/<slug>/<session-id>.jsonl` for a conversation and
// `<projects>/<slug>/<session-id>/subagents/agent-<id>.jsonl` for each agent it
// spawned. Only the depth tells them apart, and the difference is not marginal:
// of 5275 transcripts on this machine, 3264 are subagents. Recursing blindly
// buries every real conversation under the agents it spawned — including, while
// this very feature was being built, its own implementers and reviewers.
func IsTopLevelTranscript(projectsRoot, p string) bool {
	rel, err := filepath.Rel(projectsRoot, p)
	if err != nil {
		return false
	}
	// exactly <slug>/<file>.jsonl — one separator, no deeper nesting
	return len(strings.Split(filepath.ToSlash(rel), "/")) == 2
}

// claudeSessions indexes every conversation under claudeHome/projects.
func claudeSessions(claudeHome string) []Session {
	root := filepath.Join(claudeHome, "projects")
	var out []Session
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".jsonl") {
			return nil
		}
		if !IsTopLevelTranscript(root, p) {
			return nil
		}
		if s, ok := parseClaude(p); ok {
			out = append(out, s)
		}
		return nil
	})
	return out
}

package transcript

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// codexHead bounds the search for the first human message. In a real rollout it
// sits behind the session_meta, the developer messages (AGENTS.md and the base
// instructions) and the world_state record.
const codexHead = 64

type codexRecord struct {
	Timestamp string `json:"timestamp"`
	Type      string `json:"type"`
	Payload   struct {
		Type         string `json:"type"`
		ID           string `json:"id"`
		SessionID    string `json:"session_id"`
		Cwd          string `json:"cwd"`
		ThreadSource string `json:"thread_source"`
		Originator   string `json:"originator"`
		Message      string `json:"message"`
	} `json:"payload"`
}

// codexTUI is the originator of a session a human started in the Codex TUI.
//
// Everything else is a program driving Codex: `Claude Code` marks the threads
// the codex plugin spawns from a Claude session, and `codex_exec` marks
// scripted runs. On this machine those outnumber the human's own threads three
// to one, and their first message is a task prompt, not a question anyone asked.
// This is the Codex-side twin of the entrypoint filter in parseClaude.
const codexTUI = "codex-tui"

// parseCodex reads one ~/.codex/sessions/YYYY/MM/DD/rollout-*.jsonl.
//
// Two filters keep the board human. Subagent threads (thread_source) are Codex's
// own children; non-TUI originators are other programs' children. Neither is a
// conversation anyone would want to resume.
//
// The resume ID is payload.id, not payload.session_id — in a fork or a subagent
// the latter points at the parent.
func parseCodex(path string) (Session, bool) {
	lines, mod, err := head(path, codexHead)
	if err != nil || len(lines) == 0 {
		return Session{}, false
	}

	var meta codexRecord
	if json.Unmarshal(lines[0], &meta) != nil || meta.Type != "session_meta" {
		return Session{}, false
	}
	if meta.Payload.ThreadSource == "subagent" {
		return Session{}, false
	}
	// An absent originator predates the field: keep it, as parseClaude keeps a
	// transcript with no entrypoint. Hiding a human's conversation is the worse
	// failure of the two.
	if o := meta.Payload.Originator; o != "" && o != codexTUI {
		return Session{}, false
	}
	if meta.Payload.ID == "" || meta.Payload.Cwd == "" {
		return Session{}, false
	}

	s := Session{
		Engine:    EngineCodex,
		ID:        meta.Payload.ID,
		Cwd:       meta.Payload.Cwd,
		UpdatedAt: mod,
		File:      path,
	}
	if t, err := time.Parse(time.RFC3339, meta.Timestamp); err == nil {
		s.StartedAt = t
	} else {
		s.StartedAt = mod
	}

	for _, l := range lines[1:] {
		var r codexRecord
		if json.Unmarshal(l, &r) != nil {
			continue
		}
		if r.Type == "event_msg" && r.Payload.Type == "user_message" && r.Payload.Message != "" {
			s.Title = clip(r.Payload.Message)
			break
		}
	}
	return s, true
}

// codexSessions indexes every rollout under codexHome/sessions.
func codexSessions(codexHome string) []Session {
	root := filepath.Join(codexHome, "sessions")
	var out []Session
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		base := filepath.Base(p)
		if !strings.HasPrefix(base, "rollout-") || !strings.HasSuffix(base, ".jsonl") {
			return nil
		}
		if s, ok := parseCodex(p); ok {
			out = append(out, s)
		}
		return nil
	})
	return out
}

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
		Message      string `json:"message"`
	} `json:"payload"`
}

// parseCodex reads one ~/.codex/sessions/YYYY/MM/DD/rollout-*.jsonl.
//
// Subagent threads are dropped. On this machine they outnumber human threads
// several to one: they are Codex's own children, and a board full of them is
// noise. thread_source == "user" is the only thing a human started.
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

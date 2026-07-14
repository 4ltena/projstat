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
	Type      string `json:"type"`
	Cwd       string `json:"cwd"`
	Timestamp string `json:"timestamp"`
	Message   struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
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

// claudeSessions indexes every transcript under claudeHome/projects.
func claudeSessions(claudeHome string) []Session {
	root := filepath.Join(claudeHome, "projects")
	var out []Session
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".jsonl") {
			return nil
		}
		if s, ok := parseClaude(p); ok {
			out = append(out, s)
		}
		return nil
	})
	return out
}

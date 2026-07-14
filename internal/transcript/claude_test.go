package transcript

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestParseClaude(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "projects", "-Users-kn-File-projects", "2003e3ad-95fe-41cf-9eca-e16ca572bc8b.jsonl")
	writeFile(t, p, `{"type":"last-prompt","leafUuid":"x","sessionId":"2003e3ad-95fe-41cf-9eca-e16ca572bc8b"}
{"type":"mode","mode":"normal"}
{"parentUuid":null,"type":"attachment","cwd":"/Users/kn/File/projects","attachment":{"type":"hook_success"}}
{"type":"user","cwd":"/Users/kn/File/projects","timestamp":"2026-07-14T04:24:58.538Z","message":{"role":"user","content":"projstat の完成度を上げたい"}}
{"type":"assistant","cwd":"/Users/kn/File/projects","message":{"role":"assistant","content":"はい"}}
`)

	s, ok := parseClaude(p)
	if !ok {
		t.Fatal("parseClaude returned !ok")
	}
	if s.Engine != EngineClaude {
		t.Errorf("Engine = %q, want claude", s.Engine)
	}
	if s.ID != "2003e3ad-95fe-41cf-9eca-e16ca572bc8b" {
		t.Errorf("ID = %q, want the file's basename", s.ID)
	}
	if s.Cwd != "/Users/kn/File/projects" {
		t.Errorf("Cwd = %q", s.Cwd)
	}
	if s.Title != "projstat の完成度を上げたい" {
		t.Errorf("Title = %q", s.Title)
	}
	if s.StartedAt.IsZero() {
		t.Error("StartedAt is zero")
	}
}

func TestParseClaudeArrayContent(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "abc.jsonl")
	writeFile(t, p, `{"type":"user","cwd":"/x/y","message":{"content":[{"type":"text","text":"配列で来る本文"}]}}
`)
	s, ok := parseClaude(p)
	if !ok {
		t.Fatal("!ok")
	}
	if s.Title != "配列で来る本文" {
		t.Errorf("Title = %q, want the text part", s.Title)
	}
}

func TestParseClaudeNoCwdIsDropped(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "abc.jsonl")
	writeFile(t, p, `{"type":"mode","mode":"normal"}
{"type":"summary","summary":"x"}
`)
	if _, ok := parseClaude(p); ok {
		t.Error("a transcript with no cwd must be dropped: it cannot be mapped to a project")
	}
}

func TestParseClaudeStripsSystemReminder(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "abc.jsonl")
	writeFile(t, p, `{"type":"user","cwd":"/x","message":{"content":"<system-reminder>\nnoise\n</system-reminder>\n本当の依頼"}}
`)
	s, _ := parseClaude(p)
	if s.Title != "本当の依頼" {
		t.Errorf("Title = %q, want the prompt with the reminder stripped", s.Title)
	}
}

func TestClaudeSessionsSkipsNonJSONL(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, "projects", "-x", "a.jsonl"),
		`{"type":"user","cwd":"/x","message":{"content":"hi"}}`+"\n")
	writeFile(t, filepath.Join(home, "projects", "-x", "notes.md"), "ignore me\n")

	got := claudeSessions(home)
	if len(got) != 1 {
		t.Fatalf("len = %d, want 1 (only *.jsonl)", len(got))
	}
	if got[0].ID != "a" {
		t.Errorf("ID = %q, want a", got[0].ID)
	}
}

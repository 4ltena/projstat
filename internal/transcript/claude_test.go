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

// 会話が起こしたエージェントは <slug>/<session-id>/subagents/ に自分の transcript を
// 書く。実機では 5275 本のうち 3264 本がこれで、素朴に再帰すると人間の会話が、その会話が
// 起こしたエージェントの山に埋もれる。この機能を作っている最中の実装者とレビュアが、
// まさにそれで盤に並んだ。
func TestClaudeSessionsSkipsSubagentTranscripts(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "projects")
	writeFile(t, filepath.Join(root, "-x", "2003e3ad.jsonl"),
		`{"type":"user","entrypoint":"cli","cwd":"/x","message":{"content":"人の会話"}}`+"\n")
	writeFile(t, filepath.Join(root, "-x", "2003e3ad", "subagents", "agent-a65e063a.jsonl"),
		`{"type":"user","entrypoint":"cli","cwd":"/x","message":{"content":"You are implementing Task 1"}}`+"\n")

	got := claudeSessions(home)
	if len(got) != 1 {
		t.Fatalf("len = %d, want 1 — the subagents/ transcript must not be indexed", len(got))
	}
	if got[0].ID != "2003e3ad" {
		t.Errorf("ID = %q, want the conversation, not its agent", got[0].ID)
	}
}

// サブエージェントは自分の transcript ファイルと自分の session ID を持つ。実機では
// 1つの projects ルートに 1813 本のうち 1507 本が sdk 由来で、弾かなければ人間の対話が
// 「Review this change for security vulnerabilities」の山に埋もれる。
func TestParseClaudeDropsSDKSpawnedSessions(t *testing.T) {
	for _, entry := range []string{"sdk-py", "sdk-cli"} {
		t.Run(entry, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "sub.jsonl")
			writeFile(t, p, `{"type":"user","entrypoint":"`+entry+`","cwd":"/x","message":{"content":"Review this change for security vulnerabilities."}}`+"\n")
			if _, ok := parseClaude(p); ok {
				t.Errorf("an %s session was indexed; the board must show conversations a human started", entry)
			}
		})
	}
}

func TestParseClaudeKeepsInteractiveSessions(t *testing.T) {
	// entrypoint の無い古い transcript も残す。人間の対話を隠すほうが、エージェントの
	// 対話を1本混ぜるより悪い。
	for _, entry := range []string{`"entrypoint":"cli",`, `"entrypoint":"claude-desktop",`, ``} {
		p := filepath.Join(t.TempDir(), "main.jsonl")
		writeFile(t, p, `{"type":"user",`+entry+`"cwd":"/x","message":{"content":"人が打った依頼"}}`+"\n")
		s, ok := parseClaude(p)
		if !ok {
			t.Fatalf("entrypoint %q was dropped", entry)
		}
		if s.Title != "人が打った依頼" {
			t.Errorf("Title = %q", s.Title)
		}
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

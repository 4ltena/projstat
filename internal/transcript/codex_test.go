package transcript

import (
	"path/filepath"
	"testing"
)

const codexUserRollout = `{"timestamp":"2026-07-14T04:14:33.000Z","type":"session_meta","payload":{"session_id":"019f5ed5-700c-7fa0-b814-99939f5574d1","id":"019f5ed5-700c-7fa0-b814-99939f5574d1","cwd":"/Users/kn/File/projects","originator":"codex-tui","thread_source":"user"}}
{"timestamp":"2026-07-14T04:14:33.100Z","type":"event_msg","payload":{"type":"task_started","turn_id":"t1"}}
{"timestamp":"2026-07-14T04:14:33.200Z","type":"response_item","payload":{"type":"message","role":"developer","content":[{"type":"input_text","text":"You are Codex"}]}}
{"timestamp":"2026-07-14T04:14:33.300Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"# AGENTS.md の注入。これはユーザー発話ではない"}]}}
{"timestamp":"2026-07-14T04:14:34.000Z","type":"event_msg","payload":{"type":"user_message","message":"Cactus Needle を活用できるものはないか"}}
`

// Codex を駆動しているのが人間とは限らない。codex プラグインは Claude Code から
// スレッドを起こし（originator="Claude Code"）、スクリプトは codex_exec で起こす。
// 実機ではそれらが人間のスレッドの3倍あり、先頭のメッセージは誰も尋ねていない
// タスク指示文である。
func TestParseCodexDropsNonTUIOriginators(t *testing.T) {
	for _, orig := range []string{"Claude Code", "codex_exec"} {
		t.Run(orig, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "rollout-x.jsonl")
			writeFile(t, p, `{"type":"session_meta","payload":{"id":"019f","cwd":"/x","originator":"`+orig+`","thread_source":"user"}}
{"type":"event_msg","payload":{"type":"user_message","message":"<task> Run a stop-gate review"}}
`)
			if _, ok := parseCodex(p); ok {
				t.Errorf("an originator=%q thread was indexed; it is a program's thread, not a human's", orig)
			}
		})
	}
}

// originator の無い古い rollout は残す（parseClaude が entrypoint 無しを残すのと同じ理由）。
func TestParseCodexKeepsRolloutWithNoOriginator(t *testing.T) {
	p := filepath.Join(t.TempDir(), "rollout-old.jsonl")
	writeFile(t, p, `{"type":"session_meta","payload":{"id":"019f","cwd":"/x","thread_source":"user"}}
{"type":"event_msg","payload":{"type":"user_message","message":"古い rollout"}}
`)
	s, ok := parseCodex(p)
	if !ok {
		t.Fatal("a rollout predating the originator field was dropped")
	}
	if s.Title != "古い rollout" {
		t.Errorf("Title = %q", s.Title)
	}
}

func TestParseCodexUserThread(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "sessions", "2026", "07", "14",
		"rollout-2026-07-14T13-14-33-019f5ed5-700c-7fa0-b814-99939f5574d1.jsonl")
	writeFile(t, p, codexUserRollout)

	s, ok := parseCodex(p)
	if !ok {
		t.Fatal("!ok")
	}
	if s.Engine != EngineCodex {
		t.Errorf("Engine = %q", s.Engine)
	}
	if s.ID != "019f5ed5-700c-7fa0-b814-99939f5574d1" {
		t.Errorf("ID = %q, want payload.id", s.ID)
	}
	if s.Cwd != "/Users/kn/File/projects" {
		t.Errorf("Cwd = %q", s.Cwd)
	}
	if s.Title != "Cactus Needle を活用できるものはないか" {
		t.Errorf("Title = %q — the title must come from event_msg/user_message, "+
			"not from the response_item whose role is user (that is the AGENTS.md injection)", s.Title)
	}
}

func TestParseCodexSubagentIsDropped(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "rollout-sub.jsonl")
	writeFile(t, p, `{"type":"session_meta","payload":{"id":"019f5edc-486e","session_id":"019f5e58-7591","cwd":"/Users/kn/File/projects","thread_source":"subagent"}}
`)
	if _, ok := parseCodex(p); ok {
		t.Error("a subagent thread must be dropped: the board shows threads a human started")
	}
}

func TestCodexSessionsWalksDateDirs(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, "sessions", "2026", "07", "14", "rollout-a-019f.jsonl"), codexUserRollout)
	writeFile(t, filepath.Join(home, "sessions", "2026", "07", "13", "rollout-b.jsonl"),
		`{"type":"session_meta","payload":{"id":"b","cwd":"/x","thread_source":"subagent"}}`+"\n")

	got := codexSessions(home)
	if len(got) != 1 {
		t.Fatalf("len = %d, want 1 (the subagent rollout must not appear)", len(got))
	}
}

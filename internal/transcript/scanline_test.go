package transcript

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHeadSkipsOverlongLinesAndKeepsGoing(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.jsonl")
	// Claude の file-history スナップショットは実測で最大 500 KiB 前後。読む必要が
	// 無いので捨てる。捨てても後続の行は読み続けなければならない。
	huge := strings.Repeat("x", 400*1024)
	body := "first\n" + huge + "\nthird\n"
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	lines, mod, err := head(p, 8)
	if err != nil {
		t.Fatalf("head: %v", err)
	}
	if mod.IsZero() {
		t.Error("mod time is zero")
	}
	got := make([]string, len(lines))
	for i, l := range lines {
		got[i] = string(l)
	}
	want := []string{"first", "third"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("head = %v, want %v (the overlong line must be skipped, not fatal)", got, want)
	}
}

// Codex の session_meta は rollout の1行目で、cwd と thread_source の唯一の在り処
// である。これを取りこぼすとセッションが盤から消える。実測 ~22 KiB。上限を下げて
// この行が落ちるようになったら、ここで気づけるようにしておく。
func TestHeadKeepsALineTheSizeOfCodexSessionMeta(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "meta.jsonl")
	meta := `{"type":"session_meta","pad":"` + strings.Repeat("m", 64*1024) + `"}`
	if err := os.WriteFile(p, []byte(meta+"\nsecond\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	lines, _, err := head(p, 4)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 2 || string(lines[0]) != meta {
		t.Fatalf("a %d-byte session_meta line was dropped; Codex sessions would vanish", len(meta))
	}
}

func TestHeadStopsAtMaxLines(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "b.jsonl")
	if err := os.WriteFile(p, []byte("1\n2\n3\n4\n5\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	lines, _, err := head(p, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 3 {
		t.Errorf("len(lines) = %d, want 3", len(lines))
	}
}

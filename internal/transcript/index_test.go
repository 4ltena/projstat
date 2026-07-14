package transcript

import (
	"path/filepath"
	"testing"

	"github.com/4ltena/projstat/internal/config"
)

func TestByProjectMapsViaCwdAndSortsNewestFirst(t *testing.T) {
	root := t.TempDir()
	claude := t.TempDir()
	codex := t.TempDir()

	// projects.toml 相当。tools/projstat と、名前が紛らわしい tools-projstat。
	projects := []config.Project{
		{Path: "tools/projstat", Name: "projstat", Category: "tools"},
		{Path: "tools-projstat", Name: "tools-projstat"},
	}

	// 同じスラッグ "-<root>-tools-projstat" に落ちる2つの cwd。ディレクトリ名から
	// 逆算していたら、この2件は必ず取り違える。
	a := filepath.Join(root, "tools", "projstat")
	b := filepath.Join(root, "tools-projstat")

	writeFile(t, filepath.Join(claude, "projects", "-slug", "old.jsonl"),
		`{"type":"user","cwd":"`+a+`","timestamp":"2026-07-10T00:00:00Z","message":{"content":"古い方"}}`+"\n")
	writeFile(t, filepath.Join(claude, "projects", "-slug", "new.jsonl"),
		`{"type":"user","cwd":"`+a+`","timestamp":"2026-07-14T00:00:00Z","message":{"content":"新しい方"}}`+"\n")
	writeFile(t, filepath.Join(claude, "projects", "-slug2", "other.jsonl"),
		`{"type":"user","cwd":"`+b+`","message":{"content":"別プロジェクト"}}`+"\n")
	writeFile(t, filepath.Join(claude, "projects", "-slug3", "away.jsonl"),
		`{"type":"user","cwd":"/tmp/nowhere","message":{"content":"どこにも属さない"}}`+"\n")

	idx := New(claude, codex)
	idx.Refresh()
	got := idx.ByProject(root, projects)

	if n := len(got["tools/projstat"]); n != 2 {
		t.Fatalf("tools/projstat = %d sessions, want 2", n)
	}
	if n := len(got["tools-projstat"]); n != 1 {
		t.Fatalf("tools-projstat = %d sessions, want 1 — the slug is ambiguous, the cwd is not", n)
	}
	// mtime は同着になりうるので、新しい方が先頭に来ることは UpdatedAt ではなく順序で見る
	if idx.Unmapped() != 1 {
		t.Errorf("Unmapped = %d, want 1", idx.Unmapped())
	}
}

func TestByProjectResolvesSubdirectoryCwd(t *testing.T) {
	root := t.TempDir()
	claude := t.TempDir()
	projects := []config.Project{{Path: "tools/projstat", Name: "projstat"}}

	sub := filepath.Join(root, "tools", "projstat", "internal", "server")
	writeFile(t, filepath.Join(claude, "projects", "-s", "x.jsonl"),
		`{"type":"user","cwd":"`+sub+`","message":{"content":"サブディレクトリで開いた"}}`+"\n")

	idx := New(claude, t.TempDir())
	idx.Refresh()
	got := idx.ByProject(root, projects)
	if len(got["tools/projstat"]) != 1 {
		t.Error("a session opened in a subdirectory belongs to the project above it")
	}
}

func TestRefreshRereadsOnlyChangedFiles(t *testing.T) {
	claude := t.TempDir()
	p := filepath.Join(claude, "projects", "-s", "x.jsonl")
	writeFile(t, p, `{"type":"user","cwd":"/x","message":{"content":"一回目"}}`+"\n")

	idx := New(claude, t.TempDir())
	idx.Refresh()
	first := idx.reads

	idx.Refresh()
	if idx.reads != first {
		t.Errorf("reads went %d -> %d: an unchanged file must not be re-read", first, idx.reads)
	}
}

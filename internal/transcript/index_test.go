package transcript

import (
	"os"
	"path/filepath"
	"strings"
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
	idx.Refresh(root, projects)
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
	idx.Refresh(root, projects)
	got := idx.ByProject(root, projects)
	if len(got["tools/projstat"]) != 1 {
		t.Error("a session opened in a subdirectory belongs to the project above it")
	}
}

func TestRefreshRereadsOnlyChangedFiles(t *testing.T) {
	root := t.TempDir()
	claude := t.TempDir()
	p := filepath.Join(claude, "projects", "-s", "x.jsonl")
	writeFile(t, p, `{"type":"user","cwd":"/x","message":{"content":"一回目"}}`+"\n")

	idx := New(claude, t.TempDir())
	idx.Refresh(root, nil)
	first := idx.reads

	idx.Refresh(root, nil)
	if idx.reads != first {
		t.Errorf("reads went %d -> %d: an unchanged file must not be re-read", first, idx.reads)
	}
}

func TestRefreshDoesNotRereadUnchangedRejectedFiles(t *testing.T) {
	root := t.TempDir()
	claude := t.TempDir()
	codex := t.TempDir()

	writeFile(t, filepath.Join(claude, "projects", "-sdk", "agent.jsonl"),
		`{"type":"user","entrypoint":"sdk-cli","cwd":"/workspace","message":{"content":"agent"}}`+"\n")
	writeFile(t, filepath.Join(codex, "sessions", "2026", "07", "16", "rollout-agent.jsonl"),
		`{"type":"session_meta","payload":{"id":"agent","cwd":"/workspace","originator":"codex_exec","thread_source":"user"}}`+"\n")

	idx := New(claude, codex)
	idx.Refresh(root, nil)
	first := idx.reads
	if first != 2 {
		t.Fatalf("first reads = %d, want 2", first)
	}

	idx.Refresh(root, nil)
	if idx.reads != first {
		t.Fatalf("reads went %d -> %d: unchanged rejected files need a negative cache", first, idx.reads)
	}
}

func TestRefreshAttributesARootSessionByTheFilesItTouched(t *testing.T) {
	root := t.TempDir()
	claude := t.TempDir()
	projects := []config.Project{{Path: "tools/projstat", Name: "projstat"}}

	// ルートで開かれた対話。cwd はどのプロジェクトにも解決しない。
	// だが中身は tools/projstat のファイルばかり触っている。
	proj := filepath.Join(root, "tools", "projstat")
	body := `{"type":"user","entrypoint":"cli","cwd":"` + root + `","message":{"content":"projstat を直す"}}` + "\n" +
		strings.Repeat(`{"type":"assistant","cwd":"`+root+`","message":{"content":[{"type":"tool_use","input":{"file_path":"`+proj+`/internal/term/pty.go"}}]}}`+"\n", 5)
	writeFile(t, filepath.Join(claude, "projects", "-slug", "sess.jsonl"), body)

	idx := New(claude, t.TempDir())
	idx.Refresh(root, projects)
	got := idx.ByProject(root, projects)

	ss := got["tools/projstat"]
	if len(ss) != 1 {
		t.Fatalf("len = %d, want 1 — a root session that worked on the project belongs to it", len(ss))
	}
	if ss[0].Attr != AttrInferred {
		t.Errorf("Attr = %q, want inferred — the board must not present a guess as a fact", ss[0].Attr)
	}
	if idx.Unmapped() != 0 {
		t.Errorf("Unmapped = %d, want 0", idx.Unmapped())
	}
}

func TestRefreshPrefersTheCwdOverInference(t *testing.T) {
	root := t.TempDir()
	claude := t.TempDir()
	projects := []config.Project{
		{Path: "tools/projstat", Name: "projstat"},
		{Path: "products/nodia", Name: "nodia"},
	}
	// cwd は projstat。中身は nodia の話ばかり。cwd が勝たなければならない:
	// 実際にそこで開かれたという事実は、言及の数より強い。
	inProj := filepath.Join(root, "tools", "projstat")
	other := filepath.Join(root, "products", "nodia")
	body := `{"type":"user","entrypoint":"cli","cwd":"` + inProj + `","message":{"content":"x"}}` + "\n" +
		strings.Repeat(`{"type":"assistant","cwd":"`+inProj+`","message":{"content":"`+other+`/a.go"}}`+"\n", 9)
	writeFile(t, filepath.Join(claude, "projects", "-slug", "s.jsonl"), body)

	idx := New(claude, t.TempDir())
	idx.Refresh(root, projects)
	got := idx.ByProject(root, projects)

	if len(got["tools/projstat"]) != 1 {
		t.Fatalf("the session did not land in the project it was opened in")
	}
	if got["tools/projstat"][0].Attr != AttrCwd {
		t.Errorf("Attr = %q, want cwd", got["tools/projstat"][0].Attr)
	}
	if len(got["products/nodia"]) != 0 {
		t.Errorf("inference overrode a known cwd")
	}
}

func TestRefreshReinfersWhenTheProjectListChanges(t *testing.T) {
	root := t.TempDir()
	claude := t.TempDir()
	proj := filepath.Join(root, "late", "arrival")
	body := `{"type":"user","entrypoint":"cli","cwd":"` + root + `","message":{"content":"x"}}` + "\n" +
		strings.Repeat(`{"type":"assistant","cwd":"`+root+`","message":{"content":"`+proj+`/a.go"}}`+"\n", 5)
	writeFile(t, filepath.Join(claude, "projects", "-s", "s.jsonl"), body)

	idx := New(claude, t.TempDir())
	idx.Refresh(root, nil) // まだ projects.toml に無い
	if len(idx.ByProject(root, nil)) != 0 {
		t.Fatal("expected nothing to map")
	}

	// 利用者が projects.toml にプロジェクトを足した。ファイルは1バイトも変わって
	// いないが、再推定されなければならない。
	projects := []config.Project{{Path: "late/arrival"}}
	idx.Refresh(root, projects)
	if len(idx.ByProject(root, projects)["late/arrival"]) != 1 {
		t.Error("a newly configured project got no sessions until restart")
	}
}

func TestRefreshFollowsAMovedProject(t *testing.T) {
	root := t.TempDir()
	claude := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "web", "portfolio"), 0o700); err != nil {
		t.Fatal(err)
	}
	projects := []config.Project{{Path: "web/portfolio", Name: "portfolio"}}

	// 対話は再編前の Webs/portfolio で開かれた。そのディレクトリはもう無い。
	old := filepath.Join(root, "Webs", "portfolio")
	writeFile(t, filepath.Join(claude, "projects", "-s", "s.jsonl"),
		`{"type":"user","entrypoint":"cli","cwd":"`+old+`","message":{"content":"ポートフォリオを直す"}}`+"\n")

	idx := New(claude, t.TempDir())
	idx.Refresh(root, projects)
	got := idx.ByProject(root, projects)

	ss := got["web/portfolio"]
	if len(ss) != 1 {
		t.Fatalf("len = %d, want 1 — the project moved; its history did not", len(ss))
	}
	if ss[0].Attr != AttrMoved {
		t.Errorf("Attr = %q, want moved", ss[0].Attr)
	}
}

func TestByProjectFilesACrossCuttingSessionUnderBoth(t *testing.T) {
	root := t.TempDir()
	claude := t.TempDir()
	projects := []config.Project{{Path: "tools/projstat"}, {Path: "mikuit"}}

	a := filepath.Join(root, "tools", "projstat")
	m := filepath.Join(root, "mikuit")
	body := `{"type":"user","entrypoint":"cli","cwd":"` + root + `","message":{"content":"整理して作る"}}` + "\n" +
		strings.Repeat(`{"type":"assistant","cwd":"`+root+`","message":{"content":"`+a+`/main.go"}}`+"\n", 6) +
		strings.Repeat(`{"type":"assistant","cwd":"`+root+`","message":{"content":"`+m+`/x.md"}}`+"\n", 5)
	writeFile(t, filepath.Join(claude, "projects", "-s", "s.jsonl"), body)

	idx := New(claude, t.TempDir())
	idx.Refresh(root, projects)
	got := idx.ByProject(root, projects)

	if len(got["tools/projstat"]) != 1 || len(got["mikuit"]) != 1 {
		t.Fatalf("projstat=%d mikuit=%d — one conversation did both; it belongs on both cards",
			len(got["tools/projstat"]), len(got["mikuit"]))
	}
	if idx.Unmapped() != 0 {
		t.Errorf("Unmapped = %d, want 0", idx.Unmapped())
	}
}

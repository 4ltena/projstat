package scan

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
}

func TestCollect_LooseCode(t *testing.T) {
	// 生の index.html だけのプロジェクト → コード持ち(web)とみなす
	htmlDir := t.TempDir()
	write(t, filepath.Join(htmlDir, "index.html"), "<html></html>")
	if s := Collect(htmlDir); !s.HasCode || s.Lang != "web" {
		t.Fatalf("html: hasCode=%v lang=%q want true/web", s.HasCode, s.Lang)
	}

	// ブラウザ拡張 manifest.json → コード持ち(web)
	extDir := t.TempDir()
	write(t, filepath.Join(extDir, "manifest.json"), "{}")
	if s := Collect(extDir); !s.HasCode || s.Lang != "web" {
		t.Fatalf("manifest: hasCode=%v lang=%q want true/web", s.HasCode, s.Lang)
	}

	// マニフェスト(go.mod)があれば、そちらが優先される
	goDir := t.TempDir()
	write(t, filepath.Join(goDir, "go.mod"), "module x")
	write(t, filepath.Join(goDir, "main.py"), "print()")
	if s := Collect(goDir); !s.HasCode || s.Lang != "go" {
		t.Fatalf("manifest priority: hasCode=%v lang=%q want true/go", s.HasCode, s.Lang)
	}

	// コードが src/ 配下にある（トップにマニフェスト無し）→ 1階層下まで見て検出
	nestedDir := t.TempDir()
	write(t, filepath.Join(nestedDir, "README.md"), "# x")
	write(t, filepath.Join(nestedDir, "src", "app.go"), "package main")
	if s := Collect(nestedDir); !s.HasCode || s.Lang != "go" {
		t.Fatalf("nested src: hasCode=%v lang=%q want true/go", s.HasCode, s.Lang)
	}

	// docs/ 配下のコードはコード証拠に数えない（スキップ対象）
	docsCodeDir := t.TempDir()
	write(t, filepath.Join(docsCodeDir, "docs", "example.py"), "print()")
	if s := Collect(docsCodeDir); s.HasCode {
		t.Fatalf("docs/ code should be skipped: hasCode=%v want false", s.HasCode)
	}

	// ソースもマニフェストも無い（READMEのみ）→ コード無し
	docDir := t.TempDir()
	write(t, filepath.Join(docDir, "README.md"), "# just docs")
	if s := Collect(docDir); s.HasCode {
		t.Fatalf("docs-only: hasCode=%v want false", s.HasCode)
	}
}

func TestCollect_SpecsPlansProgress(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "docs/superpowers/specs/2026-06-16-x-design.md"), "# spec")
	write(t, filepath.Join(dir, "docs/superpowers/specs/2026-06-23-y-design.md"), "# spec2")
	write(t, filepath.Join(dir, "docs/superpowers/plans/2026-06-20-z.md"), "# plan")
	write(t, filepath.Join(dir, ".superpowers/sdd/progress.md"),
		"Task 1: complete\nTask 2: in-progress\nTask 3: complete\n")
	write(t, filepath.Join(dir, "go.mod"), "module x")
	write(t, filepath.Join(dir, "README.md"), "# X\n完成しました")

	s := Collect(dir)
	if s.SpecCount != 2 || s.PlanCount != 1 {
		t.Fatalf("specs/plans: got %d/%d want 2/1", s.SpecCount, s.PlanCount)
	}
	if s.LatestSpec != "2026-06-23" {
		t.Fatalf("latest spec: got %q want 2026-06-23", s.LatestSpec)
	}
	if !s.HasProgress || s.TasksTotal != 3 || s.TasksComplete != 2 {
		t.Fatalf("progress: %+v", s)
	}
	if !s.HasCode || s.Lang != "go" {
		t.Fatalf("code: hasCode=%v lang=%q", s.HasCode, s.Lang)
	}
	if !s.HasReadme || !s.DoneKeyword {
		t.Fatalf("readme: hasReadme=%v doneKeyword=%v", s.HasReadme, s.DoneKeyword)
	}
}

func TestCollectCarriesUpstreamDivergence(t *testing.T) {
	dir := t.TempDir()
	runGit(t, dir, "init")
	runGit(t, dir, "config", "user.email", "t@example.com")
	runGit(t, dir, "config", "user.name", "t")
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", "main.go")
	runGit(t, dir, "commit", "-m", "first")

	s := Collect(dir)
	if s.HasUpstream {
		t.Error("HasUpstream should be false for a repo with no remote")
	}
	if s.Ahead != 0 || s.Behind != 0 {
		t.Errorf("Ahead=%d Behind=%d, want 0 0", s.Ahead, s.Behind)
	}
}

func TestCollect_DoneKeywordRequiresAnExplicitMarker(t *testing.T) {
	tests := []struct {
		name   string
		readme string
		want   bool
	}{
		{name: "Japanese completion line", readme: "# Tool\n\n完成しました。\n", want: true},
		{name: "English status", readme: "# Tool\n\nStatus: complete\n", want: true},
		{name: "project complete heading", readme: "# Tool\n\n## Project complete\n", want: true},
		{name: "shell loop terminator", readme: "```sh\nfor x in a b; do\n  echo $x\ndone\n```\n", want: false},
		{name: "workflow directory", readme: "Move the item into `08 completed`.\n", want: false},
		{name: "ordinary prose", readme: "Run cleanup when the test is done.\n", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, filepath.Join(dir, "README.md"), tt.readme)
			write(t, filepath.Join(dir, "main.go"), "package main")
			if got := Collect(dir).DoneKeyword; got != tt.want {
				t.Fatalf("DoneKeyword = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCollectPrefersProgressLedgerOverPlan(t *testing.T) {
	dir := t.TempDir()
	mkdir(t, filepath.Join(dir, ".superpowers/sdd"))
	mkdir(t, filepath.Join(dir, "docs/superpowers/plans"))
	write(t, filepath.Join(dir, ".superpowers/sdd/progress.md"),
		"- [x] Task 1: ledger work — complete\n")
	write(t, filepath.Join(dir, "docs/superpowers/plans/2026-08-01-plan.md"),
		"## Task 1: plan work\n## Task 2: more plan work\n")

	s := Collect(dir)
	if s.TasksSource != "progress" {
		t.Errorf("TasksSource = %q, want progress", s.TasksSource)
	}
	if len(s.Tasks) != 1 || s.Tasks[0].Title != "ledger work" {
		t.Errorf("got %+v, want the ledger row", s.Tasks)
	}
}

func TestCollectFallsBackToTheNewestPlan(t *testing.T) {
	dir := t.TempDir()
	mkdir(t, filepath.Join(dir, "docs/superpowers/plans"))
	write(t, filepath.Join(dir, "docs/superpowers/plans/2026-07-01-old.md"),
		"## Task 1: old work\n")
	write(t, filepath.Join(dir, "docs/superpowers/plans/2026-08-01-new.md"),
		"## Task 1: new work\n## Task 2: also new\n")

	s := Collect(dir)
	if s.TasksSource != "plan" {
		t.Errorf("TasksSource = %q, want plan", s.TasksSource)
	}
	if len(s.Tasks) != 2 || s.Tasks[0].Title != "new work" {
		t.Errorf("got %+v, want the newest plan's rows", s.Tasks)
	}
}

// TestCollectSetsTasksTruncatedFromAPlanToo is a regression test: Collect
// used to set TasksTruncated only on the progress.md ledger path, leaving it
// false even when a plan supplied more than MaxTaskRows rows. A renderer
// reading TasksTruncated to print "… more rows not shown" would then say
// nothing was hidden when 50 rows actually were.
func TestCollectSetsTasksTruncatedFromAPlanToo(t *testing.T) {
	dir := t.TempDir()
	mkdir(t, filepath.Join(dir, "docs/superpowers/plans"))
	var body strings.Builder
	for i := 1; i <= 250; i++ {
		fmt.Fprintf(&body, "## Task %d: work\n", i)
	}
	write(t, filepath.Join(dir, "docs/superpowers/plans/2026-08-01-big.md"), body.String())

	s := Collect(dir)
	if s.TasksSource != "plan" {
		t.Fatalf("TasksSource = %q, want plan", s.TasksSource)
	}
	if len(s.Tasks) != 200 {
		t.Errorf("got %d tasks, want the cap of 200", len(s.Tasks))
	}
	if !s.TasksTruncated {
		t.Error("want TasksTruncated when a plan supplies more than 200 rows")
	}
}

func TestCollectReportsNoTasksWhenNeitherSourceExists(t *testing.T) {
	dir := t.TempDir()
	s := Collect(dir)
	if s.TasksSource != "" || len(s.Tasks) != 0 {
		t.Errorf("TasksSource=%q Tasks=%+v, want empty", s.TasksSource, s.Tasks)
	}
}

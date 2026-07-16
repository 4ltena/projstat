package scan

import (
	"os"
	"path/filepath"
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

func TestCollect_ClaudeMd(t *testing.T) {
	withDir := t.TempDir()
	write(t, filepath.Join(withDir, "CLAUDE.md"), "# project instructions")
	if s := Collect(withDir); !s.HasClaudeMd {
		t.Fatalf("CLAUDE.md present: HasClaudeMd=%v want true", s.HasClaudeMd)
	}

	withoutDir := t.TempDir()
	write(t, filepath.Join(withoutDir, "README.md"), "# x")
	if s := Collect(withoutDir); s.HasClaudeMd {
		t.Fatalf("no CLAUDE.md: HasClaudeMd=%v want false", s.HasClaudeMd)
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

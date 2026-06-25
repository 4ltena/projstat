package server

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/4ltena/projstat/internal/config"
	"github.com/4ltena/projstat/internal/enrich"
)

func mkfile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestBuild_ClassifiesProjects(t *testing.T) {
	root := t.TempDir()
	// a planning project: spec only
	mkfile(t, filepath.Join(root, "Idea", "docs/superpowers/specs/2026-06-01-x-design.md"), "# x")
	// a coding project: progress partial
	mkfile(t, filepath.Join(root, "Work", "docs/superpowers/plans/2026-06-02-y.md"), "# y")
	mkfile(t, filepath.Join(root, "Work", ".superpowers/sdd/progress.md"), "Task 1: complete\nTask 2: in-progress\n")

	cfg := config.Config{Projects: []config.Project{
		{Path: "Idea", Name: "Idea"},
		{Path: "Work", Name: "Work"},
	}}
	e := enrich.New("", filepath.Join(root, "cache.json"))
	got := Build(cfg, root, e, 1_750_000_000)

	by := map[string]string{}
	for _, p := range got {
		by[p.Name] = string(p.Stage) + ":" + p.SubStage
	}
	if by["Idea"] != "planning:② 企画書ドラフト" {
		t.Errorf("Idea: got %q", by["Idea"])
	}
	if by["Work"] != "coding:④ 実装中" {
		t.Errorf("Work: got %q", by["Work"])
	}
}

func TestBuild_StageOverride(t *testing.T) {
	root := t.TempDir()
	mkfile(t, filepath.Join(root, "A", "go.mod"), "module a")
	cfg := config.Config{Projects: []config.Project{
		{Path: "A", Name: "A", StageOverride: "done"},
	}}
	e := enrich.New("", filepath.Join(root, "cache.json"))
	got := Build(cfg, root, e, 1_750_000_000)
	if got[0].Stage != "done" || got[0].SubStage != "⑥ 完成" || got[0].Confidence != "high" {
		t.Fatalf("override should yield consistent done/⑥/high: %+v", got[0])
	}
}

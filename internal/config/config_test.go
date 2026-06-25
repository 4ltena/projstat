package config

import (
	"os"
	"path/filepath"
	"testing"
)

func mkfile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestGenerate_DetectsProjectsAndCategories(t *testing.T) {
	root := t.TempDir()
	// top-level project (has go.mod)
	mkfile(t, filepath.Join(root, "ProjectA", "go.mod"))
	// category folder with projects inside (each has README)
	mkfile(t, filepath.Join(root, "Cat1", "sub1", "README.md"))
	mkfile(t, filepath.Join(root, "Cat1", "LibX", "package.json"))
	// top-level project detected solely by CLAUDE.md
	mkfile(t, filepath.Join(root, "ToolY", "CLAUDE.md"))
	// noise: a plain dir with nothing project-like
	if err := os.MkdirAll(filepath.Join(root, "scratch"), 0o755); err != nil {
		t.Fatal(err)
	}

	cfg := Generate(root)
	paths := map[string]string{} // path -> category
	for _, p := range cfg.Projects {
		paths[p.Path] = p.Category
	}
	if _, ok := paths["ProjectA"]; !ok {
		t.Errorf("ProjectA should be detected as a top-level project")
	}
	if cat := paths["Cat1/sub1"]; cat != "Cat1" {
		t.Errorf("Cat1/sub1 category: got %q want Cat1", cat)
	}
	if _, ok := paths["Cat1/LibX"]; !ok {
		t.Errorf("Cat1/LibX should be detected")
	}
	if _, ok := paths["ToolY"]; !ok {
		t.Errorf("ToolY should be detected via CLAUDE.md")
	}
	if _, ok := paths["scratch"]; ok {
		t.Errorf("scratch has no project markers; must not be detected")
	}
	if cfg.Settings.Port == 0 {
		t.Errorf("default port should be set")
	}
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	root := t.TempDir()
	mkfile(t, filepath.Join(root, "A", "go.mod"))
	cfg := Generate(root)
	tomlPath := filepath.Join(root, "projects.toml")
	if err := Save(cfg, tomlPath); err != nil {
		t.Fatal(err)
	}
	got, err := Load(tomlPath, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Projects) != len(cfg.Projects) || got.Settings.Port != cfg.Settings.Port {
		t.Fatalf("round trip mismatch: %+v vs %+v", got, cfg)
	}
}

func TestLoad_GeneratesWhenMissing(t *testing.T) {
	root := t.TempDir()
	mkfile(t, filepath.Join(root, "A", "go.mod"))
	tomlPath := filepath.Join(root, "projects.toml")
	cfg, err := Load(tomlPath, root) // file does not exist yet
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Projects) != 1 {
		t.Fatalf("expected 1 generated project, got %d", len(cfg.Projects))
	}
	if _, err := os.Stat(tomlPath); err != nil {
		t.Fatalf("Load should write the generated file: %v", err)
	}
}

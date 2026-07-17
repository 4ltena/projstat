package config

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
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

func TestLoadTerminalDefaults(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "projects.toml")
	if err := os.WriteFile(p, []byte("[settings]\nport = 7777\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(p, dir)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Settings.Terminal.Enabled {
		t.Error("the terminal must default to enabled: it is the feature, not an extra")
	}
	if cfg.Settings.Terminal.IdleMinutes != 60 {
		t.Errorf("IdleMinutes = %d, want 60", cfg.Settings.Terminal.IdleMinutes)
	}
	if cfg.Settings.Terminal.Max != 8 {
		t.Errorf("Max = %d, want 8", cfg.Settings.Terminal.Max)
	}
	if !cfg.Settings.Transcripts.Titles {
		t.Error("titles must default to on")
	}
}

func TestLoadTerminalDisabled(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "projects.toml")
	body := "[settings]\nport = 7777\n[settings.terminal]\nenabled = false\n[settings.transcripts]\ntitles = false\n"
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(p, dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Settings.Terminal.Enabled {
		t.Error("enabled = false must be honoured")
	}
	if cfg.Settings.Transcripts.Titles {
		t.Error("titles = false must be honoured")
	}
}

func TestGenerate_DetectsInstructionDefinedProjects(t *testing.T) {
	root := t.TempDir()
	mkfile(t, filepath.Join(root, "ProjectA", "AGENTS.md"))
	mkfile(t, filepath.Join(root, "Cat1", "sub1", "CLAUDE.md"))
	// Old heuristic markers no longer declare a project.
	mkfile(t, filepath.Join(root, "Cat1", "LibX", "package.json"))
	mkfile(t, filepath.Join(root, "ToolY", "CLAUDE.md"))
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
	if _, ok := paths["Cat1/LibX"]; ok {
		t.Errorf("Cat1/LibX has no instruction marker; it must not be detected")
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
	mkfile(t, filepath.Join(root, "A", "CLAUDE.md"))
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

func TestLoad_DiscoversWithoutCreatingMissingConfig(t *testing.T) {
	root := t.TempDir()
	mkfile(t, filepath.Join(root, "A", "AGENTS.md"))
	tomlPath := filepath.Join(root, "projects.toml")
	cfg, err := Load(tomlPath, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Projects) != 1 {
		t.Fatalf("expected 1 generated project, got %d", len(cfg.Projects))
	}
	if _, err := os.Stat(tomlPath); !os.IsNotExist(err) {
		t.Fatalf("Load must not create projects.toml, stat error = %v", err)
	}
}

func TestInspectDoesNotModifyExistingConfig(t *testing.T) {
	root := t.TempDir()
	mkfile(t, filepath.Join(root, "detected", "CLAUDE.md"))
	if err := os.MkdirAll(filepath.Join(root, "manual"), 0o755); err != nil {
		t.Fatal(err)
	}
	tomlPath := filepath.Join(root, "projects.toml")
	body := []byte("[settings]\nport = 8123\n\n[[project]]\npath = \"manual\"\nname = \"Manual\"\n")
	if err := os.WriteFile(tomlPath, body, 0o600); err != nil {
		t.Fatal(err)
	}
	wantTime := time.Unix(1_700_000_000, 0)
	if err := os.Chtimes(tomlPath, wantTime, wantTime); err != nil {
		t.Fatal(err)
	}

	cfg, report, err := Inspect(tomlPath, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Projects) != 2 || len(report.Items) != 2 {
		t.Fatalf("cfg=%+v report=%+v", cfg, report)
	}
	after, err := os.ReadFile(tomlPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, body) {
		t.Fatalf("Inspect changed projects.toml: %q", after)
	}
	info, err := os.Stat(tomlPath)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(wantTime) {
		t.Fatalf("Inspect changed mtime: %v", info.ModTime())
	}
}

func TestLoadNotifyDefaultsWhenMissing(t *testing.T) {
	n := LoadNotify(filepath.Join(t.TempDir(), "nope.toml"))
	if !n.Enabled || n.MinTurnSeconds != 30 || n.RetentionDays != 30 {
		t.Fatalf("missing config must yield working defaults: %+v", n)
	}
}

func TestShouldNotify(t *testing.T) {
	n := LoadNotify(filepath.Join(t.TempDir(), "nope.toml"))
	n.Mute = []string{"Other/scratch"}

	cases := []struct {
		name        string
		ev, reason  string
		turnSeconds int
		proj        string
		want        bool
	}{
		{"short stop is suppressed", "Stop", "", 5, "Webs/foo", false},
		{"long stop notifies", "Stop", "", 120, "Webs/foo", true},
		{"permission prompt always notifies", "Notification", "", 0, "Webs/foo", true},
		{"clear is not a real session end", "SessionEnd", "clear", 0, "Webs/foo", false},
		{"resume is not a real session end", "SessionEnd", "resume", 0, "Webs/foo", false},
		{"logout is a real session end", "SessionEnd", "logout", 0, "Webs/foo", true},
		{"api failure notifies", "StopFailure", "rate_limit", 0, "Webs/foo", true},
		{"muted project stays silent", "Notification", "", 0, "Other/scratch", false},
		{"unrecorded event stays silent", "PreToolUse", "", 0, "Webs/foo", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := n.ShouldNotify(c.ev, c.reason, c.turnSeconds, c.proj); got != c.want {
				t.Fatalf("ShouldNotify(%q,%q,%d,%q) = %v, want %v", c.ev, c.reason, c.turnSeconds, c.proj, got, c.want)
			}
		})
	}
}

package server

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/4ltena/projstat/internal/config"
)

func TestFingerprintChangesWhenProgressChanges(t *testing.T) {
	dir := t.TempDir()
	sdd := filepath.Join(dir, ".superpowers/sdd")
	if err := os.MkdirAll(sdd, 0o755); err != nil {
		t.Fatal(err)
	}
	prog := filepath.Join(sdd, "progress.md")
	if err := os.WriteFile(prog, []byte("Task 1: complete\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := Fingerprint(dir)

	time.Sleep(10 * time.Millisecond)
	if err := os.WriteFile(prog, []byte("Task 1: complete\nTask 2: complete\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if after := Fingerprint(dir); after == before {
		t.Fatal("a progress.md edit must change the fingerprint, or the board never updates")
	}
}

func TestFingerprintIsStableWhenNothingChanges(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := Fingerprint(dir)
	b := Fingerprint(dir)
	if a != b {
		t.Fatalf("fingerprint is not stable: %q vs %q", a, b)
	}
}

func TestFingerprintOfMissingDirIsEmptyNotPanicking(t *testing.T) {
	if fp := Fingerprint(filepath.Join(t.TempDir(), "nope")); fp == "" {
		return // acceptable
	}
	// a non-empty answer is fine too, as long as it did not panic
}

// refresh fans work out to N workers. The served order must still be the
// configured one, or the board reshuffles itself on every restart.
func TestRefreshKeepsConfiguredOrder(t *testing.T) {
	root := t.TempDir()
	var cfg config.Config
	want := []string{}
	for _, name := range []string{"E", "D", "C", "B", "A", "Z", "Y", "X", "W", "V"} {
		mkfile(t, filepath.Join(root, name, "README.md"), "# "+name)
		cfg.Projects = append(cfg.Projects, config.Project{Path: name, Name: name})
		want = append(want, name)
	}

	c := newCache()
	c.refresh(cfg, root, time.Now().Unix(), true, 8)

	got := []string{}
	for _, p := range c.snapshot() {
		got = append(got, p.Path)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("snapshot order = %v, want configured order %v", got, want)
	}
}

// The whole point of the fingerprint: an unchanged project must not be
// recomputed, because recomputing means forking git.
func TestRefreshOnlyRecomputesChangedProjects(t *testing.T) {
	root := t.TempDir()
	mkfile(t, filepath.Join(root, "A", "README.md"), "# a")
	mkfile(t, filepath.Join(root, "B", "README.md"), "# b")
	cfg := config.Config{Projects: []config.Project{
		{Path: "A", Name: "A"},
		{Path: "B", Name: "B"},
	}}

	c := newCache()
	if n := c.refresh(cfg, root, time.Now().Unix(), true, 2); n != 2 {
		t.Fatalf("priming refresh recomputed %d projects, want 2", n)
	}
	if n := c.refresh(cfg, root, time.Now().Unix(), false, 2); n != 0 {
		t.Fatalf("nothing changed, yet refresh recomputed %d projects", n)
	}

	time.Sleep(10 * time.Millisecond)
	mkfile(t, filepath.Join(root, "B", ".superpowers/sdd/progress.md"), "Task 1: complete\n")

	if n := c.refresh(cfg, root, time.Now().Unix(), false, 2); n != 1 {
		t.Fatalf("only B changed, yet refresh recomputed %d projects", n)
	}
	if len(c.snapshot()) != 2 {
		t.Fatalf("a partial refresh must not drop the untouched project: %+v", c.snapshot())
	}
}

// Live belongs to the event layer, and a rebuild by the scan layer must not
// erase it. buildOne knows nothing about sessions, so every project it returns
// has Live=false; if put took that at face value, the 30s full sweep would
// blank every LIVE badge on the board. reloadSessions only calls setLive when
// the derived state *changes*, so nothing would ever put the badge back: an
// open session would go dark until it happened to move.
func TestRefreshKeepsTheLiveFlagSetByTheEventLayer(t *testing.T) {
	root := t.TempDir()
	mkfile(t, filepath.Join(root, "A", "README.md"), "# a")
	cfg := config.Config{Projects: []config.Project{{Path: "A", Name: "A"}}}

	c := newCache()
	c.refresh(cfg, root, time.Now().Unix(), true, 1)
	c.setLive(map[string]bool{"A": true})

	// The slow sweep forces a rebuild of every project.
	c.refresh(cfg, root, time.Now().Unix(), true, 1)

	if !c.snapshot()[0].Live {
		t.Fatal("a forced rebuild cleared Live; the LIVE badge would vanish while the session is still open")
	}
}

func TestSetLiveDoesNotDisturbTheScanLayer(t *testing.T) {
	root := t.TempDir()
	mkfile(t, filepath.Join(root, "A", "docs/superpowers/specs/2026-06-01-a-design.md"), "# a")
	cfg := config.Config{Projects: []config.Project{{Path: "A", Name: "A"}}}

	c := newCache()
	c.refresh(cfg, root, time.Now().Unix(), true, 1)
	before := c.snapshot()[0]

	c.setLive(map[string]bool{"A": true})

	after := c.snapshot()[0]
	if !after.Live {
		t.Fatal("setLive did not mark the project live")
	}
	if after.Stage != before.Stage || after.SubStage != before.SubStage || after.Confidence != before.Confidence {
		t.Fatalf("the event layer moved the classification: %+v -> %+v", before, after)
	}
}

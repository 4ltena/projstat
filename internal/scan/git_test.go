package scan

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func gitInit(t *testing.T, dir string) {
	t.Helper()
	for _, args := range [][]string{
		{"init", "-q"},
		{"config", "user.email", "t@example.com"},
		{"config", "user.name", "tester"},
		{"checkout", "-q", "-b", "main"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

func TestGitSignals(t *testing.T) {
	dir := t.TempDir()
	// non-repo first
	if g := GitSignals(dir); g.IsRepo {
		t.Fatalf("expected non-repo before init")
	}
	gitInit(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("add", "-A")
	run("commit", "-q", "-m", "first")

	g := GitSignals(dir)
	if !g.IsRepo || g.CommitCount != 1 || g.Branch != "main" || g.LastCommitUnix == 0 {
		t.Fatalf("after commit: %+v", g)
	}
	if g.Dirty {
		t.Fatalf("clean tree should not be dirty")
	}
	// make it dirty
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("changed"), 0o644)
	if g2 := GitSignals(dir); !g2.Dirty {
		t.Fatalf("modified tree should be dirty")
	}
}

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

// An untracked file alone makes the tree dirty. `status --porcelain` reported it
// that way, so `--porcelain=v2 --branch` must too: passing -uno would silently
// reclassify every project whose only change is a new file.
func TestGitSignalsUntrackedFileIsDirty(t *testing.T) {
	dir := t.TempDir()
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

	if g := GitSignals(dir); g.Dirty {
		t.Fatalf("clean tree should not be dirty: %+v", g)
	}
	if err := os.WriteFile(filepath.Join(dir, "untracked.txt"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	g := GitSignals(dir)
	if !g.Dirty {
		t.Fatalf("an untracked file must make the tree dirty: %+v", g)
	}
	if g.Branch != "main" {
		t.Fatalf("branch = %q, want main", g.Branch)
	}
}

func TestParseStatusV2(t *testing.T) {
	cases := []struct {
		name       string
		out        string
		wantBranch string
		wantDirty  bool
	}{
		{
			name:       "clean main",
			out:        "# branch.oid abc123\n# branch.head main\n",
			wantBranch: "main",
		},
		{
			name:       "tracked modification",
			out:        "# branch.head feature/x\n1 .M N... 100644 100644 100644 aaa bbb file.go\n",
			wantBranch: "feature/x",
			wantDirty:  true,
		},
		{
			name:       "untracked file counts as dirty",
			out:        "# branch.head main\n? newfile.txt\n",
			wantBranch: "main",
			wantDirty:  true,
		},
		{
			name:       "detached head",
			out:        "# branch.oid abc123\n# branch.head (detached)\n",
			wantBranch: "(detached)",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			br, dirty := ParseStatusV2(c.out)
			if br != c.wantBranch || dirty != c.wantDirty {
				t.Fatalf("got (%q,%v), want (%q,%v)", br, dirty, c.wantBranch, c.wantDirty)
			}
		})
	}
}

func TestGitSignalsSkipsNonRepoWithoutForking(t *testing.T) {
	dir := t.TempDir() // no .git
	g := GitSignals(dir)
	if g.IsRepo {
		t.Fatal("a directory without .git must not be reported as a repo")
	}
	if g.CommitCount != 0 || g.Branch != "" {
		t.Fatalf("non-repo must return a zero GitInfo: %+v", g)
	}
}

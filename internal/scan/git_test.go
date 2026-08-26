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
		name string
		in   string
		want StatusV2
	}{
		{
			name: "clean main with upstream",
			in: "# branch.oid abc123\n" +
				"# branch.head main\n" +
				"# branch.upstream origin/main\n" +
				"# branch.ab +0 -0\n",
			want: StatusV2{Branch: "main", Dirty: false, Ahead: 0, Behind: 0, HasUpstream: true},
		},
		{
			name: "ahead of upstream",
			in: "# branch.head feat/artnet-lighting\n" +
				"# branch.upstream origin/feat/artnet-lighting\n" +
				"# branch.ab +19 -0\n",
			want: StatusV2{Branch: "feat/artnet-lighting", Dirty: false, Ahead: 19, Behind: 0, HasUpstream: true},
		},
		{
			name: "behind and ahead",
			in: "# branch.head main\n" +
				"# branch.upstream origin/main\n" +
				"# branch.ab +2 -5\n",
			want: StatusV2{Branch: "main", Dirty: false, Ahead: 2, Behind: 5, HasUpstream: true},
		},
		{
			name: "no upstream at all",
			in: "# branch.oid abc123\n" +
				"# branch.head main\n",
			want: StatusV2{Branch: "main", Dirty: false, Ahead: 0, Behind: 0, HasUpstream: false},
		},
		{
			// Routine after `git fetch --prune` removes a merged-and-deleted
			// remote branch: branch.<n>.remote/.merge are still configured, so
			// git emits branch.upstream, but the remote-tracking ref is gone,
			// so no branch.ab line follows. F4: this must not read as "0
			// ahead, 0 behind" (in sync).
			name: "upstream configured but its remote-tracking ref is gone",
			in: "# branch.oid abc123\n" +
				"# branch.head feat/gone\n" +
				"# branch.upstream origin/feat/gone\n",
			want: StatusV2{Branch: "feat/gone", Dirty: false, Ahead: 0, Behind: 0, HasUpstream: true, DivergenceUnknown: true},
		},
		{
			name: "detached HEAD",
			in: "# branch.oid abc123\n" +
				"# branch.head (detached)\n",
			want: StatusV2{Branch: "(detached)", Dirty: false, Ahead: 0, Behind: 0, HasUpstream: false},
		},
		{
			name: "dirty tree",
			in: "# branch.head main\n" +
				"# branch.upstream origin/main\n" +
				"# branch.ab +0 -0\n" +
				"1 .M N... 100644 100644 100644 aaa bbb main.go\n",
			want: StatusV2{Branch: "main", Dirty: true, Ahead: 0, Behind: 0, HasUpstream: true},
		},
		{
			name: "untracked counts as dirty",
			in: "# branch.head main\n" +
				"? notes.txt\n",
			want: StatusV2{Branch: "main", Dirty: true, HasUpstream: false},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ParseStatusV2(c.in)
			if got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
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

func TestGitSignalsWithoutUpstream(t *testing.T) {
	dir := t.TempDir()
	runGit(t, dir, "init")
	runGit(t, dir, "config", "user.email", "t@example.com")
	runGit(t, dir, "config", "user.name", "t")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", "a.txt")
	runGit(t, dir, "commit", "-m", "first")

	g := GitSignals(dir)
	if !g.IsRepo {
		t.Fatal("want IsRepo")
	}
	if g.HasUpstream {
		t.Error("a fresh repo has no upstream")
	}
	if g.Ahead != 0 {
		t.Errorf("Ahead = %d, want 0 when there is no upstream", g.Ahead)
	}
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestGitSignalsRealRemote is the end-to-end test the HasUpstream/Ahead/
// Behind path never had: every other HasUpstream:true assertion in this file
// is a hand-authored ParseStatusV2 string, and both other end-to-end tests
// (TestGitSignals, TestGitSignalsWithoutUpstream) only ever exercise a repo
// with no remote at all. Those three fields feed four of health's rules and
// one of the in-flight gate's, so this runs real git against a real bare
// remote and proves the reporting, then reproduces F4 against real git too.
func TestGitSignalsRealRemote(t *testing.T) {
	remoteDir := t.TempDir()
	runGit(t, remoteDir, "init", "--bare", "-q")

	dir1 := t.TempDir()
	gitInit(t, dir1)
	runGit(t, dir1, "remote", "add", "origin", remoteDir)
	writeFile(t, dir1, "a.txt", "one")
	runGit(t, dir1, "add", "-A")
	runGit(t, dir1, "commit", "-q", "-m", "first")
	runGit(t, dir1, "push", "-q", "-u", "origin", "main")

	if g := GitSignals(dir1); !g.IsRepo || !g.HasUpstream || g.Ahead != 0 || g.Behind != 0 || g.DivergenceUnknown {
		t.Fatalf("freshly pushed main: %+v", g)
	}

	// Clone the bare remote into a second working copy — pushing into dir1
	// directly would hit git's "refusing to update checked out branch" guard
	// — then push a commit from there so dir1 has something real to be behind.
	dir2 := t.TempDir()
	runGit(t, dir2, "clone", "-q", remoteDir, ".")
	runGit(t, dir2, "config", "user.email", "t@example.com")
	runGit(t, dir2, "config", "user.name", "tester")
	runGit(t, dir2, "checkout", "-q", "main")
	writeFile(t, dir2, "b.txt", "two")
	runGit(t, dir2, "add", "-A")
	runGit(t, dir2, "commit", "-q", "-m", "second")
	runGit(t, dir2, "push", "-q", "origin", "main")

	runGit(t, dir1, "fetch", "-q", "origin")
	if g := GitSignals(dir1); !g.HasUpstream || g.Ahead != 0 || g.Behind != 1 || g.DivergenceUnknown {
		t.Fatalf("after fetching a commit pushed from elsewhere: %+v", g)
	}

	writeFile(t, dir1, "c.txt", "three")
	runGit(t, dir1, "add", "-A")
	runGit(t, dir1, "commit", "-q", "-m", "third")
	if g := GitSignals(dir1); !g.HasUpstream || g.Ahead != 1 || g.Behind != 1 || g.DivergenceUnknown {
		t.Fatalf("ahead and behind at once: %+v", g)
	}

	// F4: a feature branch whose upstream is configured but whose
	// remote-tracking ref is gone — routine after `fetch --prune` removes a
	// merged-and-deleted branch — must not read as pushed.
	runGit(t, dir1, "checkout", "-q", "-b", "feat/gone")
	writeFile(t, dir1, "d.txt", "four")
	runGit(t, dir1, "add", "-A")
	runGit(t, dir1, "commit", "-q", "-m", "feature work")
	runGit(t, dir1, "push", "-q", "-u", "origin", "feat/gone")
	if g := GitSignals(dir1); !g.HasUpstream || g.DivergenceUnknown {
		t.Fatalf("a just-pushed feature branch should read as known and in sync: %+v", g)
	}

	runGit(t, dir1, "push", "-q", "origin", "--delete", "feat/gone")
	runGit(t, dir1, "fetch", "-q", "--prune", "origin")

	g := GitSignals(dir1)
	if !g.HasUpstream {
		t.Fatalf("branch.<n>.remote/.merge survive prune: %+v", g)
	}
	if !g.DivergenceUnknown {
		t.Fatalf("the remote-tracking ref is gone: divergence must read as unknown, got %+v", g)
	}
	if g.Ahead != 0 || g.Behind != 0 {
		t.Fatalf("unknown divergence must not report fabricated counts: %+v", g)
	}
}

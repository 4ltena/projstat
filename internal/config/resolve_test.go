package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveProjectLongestMatchWins(t *testing.T) {
	root := t.TempDir()
	projects := []Project{
		{Path: "Webs", Name: "Webs"},
		{Path: "Webs/foo", Name: "foo", Category: "Webs"},
	}
	for _, p := range projects {
		if err := os.MkdirAll(filepath.Join(root, p.Path), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	got, ok := ResolveProject(filepath.Join(root, "Webs/foo/src"), root, projects)
	if !ok || got.Path != "Webs/foo" {
		t.Fatalf("got %+v ok=%v, want the deepest project", got, ok)
	}
}

// strings.HasPrefix で書くとここが落ちる。
func TestResolveProjectRespectsSegmentBoundaries(t *testing.T) {
	root := t.TempDir()
	projects := []Project{{Path: "foo", Name: "foo"}}
	if err := os.MkdirAll(filepath.Join(root, "foo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "foo-bar"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, ok := ResolveProject(filepath.Join(root, "foo-bar"), root, projects); ok {
		t.Fatal(`"foo-bar" must not match the project "foo"`)
	}
}

func TestResolveProjectHandlesWorktrees(t *testing.T) {
	root := t.TempDir()
	projects := []Project{{Path: "Webs/foo", Name: "foo", Category: "Webs"}}
	wt := filepath.Join(root, "Webs/foo/.claude/worktrees/feat-x")
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	got, ok := ResolveProject(wt, root, projects)
	if !ok || got.Path != "Webs/foo" {
		t.Fatalf("a worktree under the project must resolve to it: %+v ok=%v", got, ok)
	}
}

func TestResolveProjectRejectsOutsideRoot(t *testing.T) {
	root := t.TempDir()
	other := t.TempDir()
	projects := []Project{{Path: "foo", Name: "foo"}}
	if _, ok := ResolveProject(other, root, projects); ok {
		t.Fatal("a cwd outside the root must not resolve")
	}
}

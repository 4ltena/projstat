package enrich

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSummarize_EmptyCmd(t *testing.T) {
	e := New("", filepath.Join(t.TempDir(), "c.json"))
	if got := e.Summarize("k", "some excerpt"); got != "" {
		t.Fatalf("empty cmd should yield empty summary, got %q", got)
	}
}

func TestSummarize_RunsCmdAndCaches(t *testing.T) {
	cache := filepath.Join(t.TempDir(), "c.json")
	// `cat {file}` echoes the excerpt back as the "summary".
	e := New("cat {file}", cache)
	got := e.Summarize("projA", "hello world")
	if got != "hello world" {
		t.Fatalf("got %q want 'hello world'", got)
	}
	if err := e.Save(); err != nil {
		t.Fatalf("save: %v", err)
	}
	// Second call with same excerpt must hit cache (use a command that would
	// fail to prove it isn't re-run).
	e2 := New("false", cache)
	if err := e2.Load(); err != nil {
		t.Fatal(err)
	}
	if got2 := e2.Summarize("projA", "hello world"); got2 != "hello world" {
		t.Fatalf("cache miss: got %q", got2)
	}
	// Different excerpt → hash changes → re-run (here cmd is `false`, returns "").
	if got3 := e2.Summarize("projA", "changed"); got3 != "" {
		t.Fatalf("changed excerpt should re-run, got %q", got3)
	}
}

func TestSave_CreatesCacheDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "projstat", ".cache")
	e := New("", filepath.Join(dir, "summaries.json"))
	if err := e.Save(); err != nil {
		t.Fatalf("Save should create parent dir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "summaries.json")); err != nil {
		t.Fatalf("cache file not written: %v", err)
	}
}

func TestShellArgs(t *testing.T) {
	if n, a := shellArgs("windows", "echo hi"); n != "cmd" || len(a) != 2 || a[0] != "/C" {
		t.Fatalf("windows: got %q %v", n, a)
	}
	if n, a := shellArgs("linux", "echo hi"); n != "sh" || len(a) != 2 || a[0] != "-c" {
		t.Fatalf("unix: got %q %v", n, a)
	}
}

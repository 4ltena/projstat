package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/4ltena/projstat/internal/hooksetup"
)

func TestRunHooksInstallCreatesBackupAndPreservesForeignHooks(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, "settings.json")
	orig := []byte(`{"hooks":{"PreToolUse":[{"matcher":"Bash","if":"Bash(git *)","hooks":[{"type":"command","command":"guard.sh"}]}]}}`)
	if err := os.WriteFile(settings, orig, 0o644); err != nil {
		t.Fatal(err)
	}

	var out, errb bytes.Buffer
	if code := runHooks([]string{"install", "--settings=" + settings}, &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}

	got, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid(got) {
		t.Fatalf("settings.json is no longer valid JSON:\n%s", got)
	}
	if hooksetup.Installed(got) != 11 {
		t.Fatalf("Installed = %d, want 11", hooksetup.Installed(got))
	}
	if !bytes.Contains(got, []byte(`"if"`)) {
		t.Fatalf("the foreign conditional key was destroyed:\n%s", got)
	}

	backups, _ := filepath.Glob(settings + ".bak-*")
	if len(backups) != 1 {
		t.Fatalf("want exactly 1 backup, got %d", len(backups))
	}
	b, _ := os.ReadFile(backups[0])
	if !bytes.Equal(b, orig) {
		t.Fatal("the backup does not match the original file")
	}
}

func TestRunHooksDryRunWritesNothing(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, "settings.json")
	orig := []byte(`{"model":"opus"}`)
	if err := os.WriteFile(settings, orig, 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if code := runHooks([]string{"install", "--settings=" + settings, "--dry-run"}, &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	got, _ := os.ReadFile(settings)
	if !bytes.Equal(got, orig) {
		t.Fatal("--dry-run modified the file")
	}
	if out.Len() == 0 {
		t.Fatal("--dry-run must print the diff it would apply")
	}
	if m, _ := filepath.Glob(settings + ".bak-*"); len(m) != 0 {
		t.Fatal("--dry-run must not create a backup")
	}
}

func TestRunHooksUninstallRoundTrips(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(settings, []byte(`{"model":"opus"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if code := runHooks([]string{"install", "--settings=" + settings}, &out, &errb); code != 0 {
		t.Fatalf("install: %s", errb.String())
	}
	if code := runHooks([]string{"uninstall", "--settings=" + settings}, &out, &errb); code != 0 {
		t.Fatalf("uninstall: %s", errb.String())
	}
	got, _ := os.ReadFile(settings)
	if hooksetup.Installed(got) != 0 {
		t.Fatalf("uninstall left entries behind:\n%s", got)
	}
	if !bytes.Contains(got, []byte("opus")) {
		t.Fatalf("uninstall destroyed unrelated settings:\n%s", got)
	}
}

func TestRunHooksPreservesFileMode(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(settings, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	runHooks([]string{"install", "--settings=" + settings}, &out, &errb)
	fi, err := os.Stat(settings)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, want 0600 preserved", fi.Mode().Perm())
	}
}

// hooksetup recognises our entries by the "projstat hook" substring. An exe name
// that breaks that predicate yields entries uninstall can never find, so whatever
// hookExe returns must survive the round trip.
func TestHookExeProducesAnEntryHooksetupOwns(t *testing.T) {
	cases := []struct {
		exe  string
		want string
	}{
		{"/usr/local/bin/projstat", "/usr/local/bin/projstat"},
		{"projstat", "projstat"},
		{"/tmp/go-build123/b001/projstat.test", "projstat"},
		{"/opt/bin/ps2", "projstat"},
	}
	for _, c := range cases {
		if got := ownable(c.exe); got != c.want {
			t.Errorf("ownable(%q) = %q, want %q", c.exe, got, c.want)
		}
	}

	merged, err := hooksetup.Merge([]byte(`{}`), hookExe())
	if err != nil {
		t.Fatal(err)
	}
	if n := hooksetup.Installed(merged); n != 11 {
		t.Fatalf("hookExe() = %q produced %d ownable entries, want 11", hookExe(), n)
	}
	removed, err := hooksetup.Remove(merged)
	if err != nil {
		t.Fatal(err)
	}
	if n := hooksetup.Installed(removed); n != 0 {
		t.Fatalf("%d entries written by hookExe() could not be removed", n)
	}
}

// The plan's four tests cover `hooks`. `purge` is the other half of this task and
// deletes a directory, so it gets the same scrutiny: the guard must hold without
// --yes, and the deletion must be confined to the events directory.

func TestRunPurgeWithoutYesDeletesNothing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PROJSTAT_HOME", home)
	events := filepath.Join(home, "events")
	if err := os.MkdirAll(events, 0o700); err != nil {
		t.Fatal(err)
	}
	seg := filepath.Join(events, "2026-07-11T00.jsonl")
	if err := os.WriteFile(seg, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out, errb bytes.Buffer
	if code := runPurge(nil, &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if _, err := os.Stat(seg); err != nil {
		t.Fatalf("purge without --yes deleted the log: %v", err)
	}
	if out.Len() == 0 {
		t.Fatal("purge without --yes must say what it would delete")
	}
}

func TestRunPurgeYesRemovesOnlyTheEventsDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PROJSTAT_HOME", home)
	events := filepath.Join(home, "events")
	if err := os.MkdirAll(events, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(events, "2026-07-11T00.jsonl"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(home, "config.toml")
	if err := os.WriteFile(cfg, []byte("[notify]\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out, errb bytes.Buffer
	if code := runPurge([]string{"--yes"}, &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if _, err := os.Stat(events); !os.IsNotExist(err) {
		t.Fatalf("the events directory survived --yes: %v", err)
	}
	if _, err := os.Stat(cfg); err != nil {
		t.Fatalf("purge deleted config.toml, which it does not own: %v", err)
	}
}

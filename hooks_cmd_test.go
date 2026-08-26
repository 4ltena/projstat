package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/4ltena/projstat/internal/event"
	"github.com/4ltena/projstat/internal/eventstore"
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

// The remaining tests cover `hooks status`'s extended report: whether
// registered command paths exist/are executable/how their mtime compares to
// the running binary, and the event log's segment/event counts. All of it is
// read-only (report, never repair) against temporary directories — never the
// user's real ~/.claude/settings.json or real state home.

// TestBuildHookCommandStatusPathDoesNotExist covers a registered entry whose
// binary was removed or never built.
func TestBuildHookCommandStatusPathDoesNotExist(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "projstat")

	st := buildHookCommandStatus(missing+" hook", nil)
	if st.Exists {
		t.Fatalf("Exists = true, want false: %+v", st)
	}
	if st.StatErr == "" {
		t.Fatalf("StatErr is empty, want the stat failure reason: %+v", st)
	}
	if st.Path != missing {
		t.Errorf("Path = %q, want %q (the \" hook\" suffix stripped)", st.Path, missing)
	}
}

// TestBuildHookCommandStatusOlderThanRunning covers the exact real-world
// finding: a registered binary stat's older than the currently running one,
// by a reportable delta.
func TestBuildHookCommandStatusOlderThanRunning(t *testing.T) {
	dir := t.TempDir()
	registered := filepath.Join(dir, "projstat-old")
	running := filepath.Join(dir, "projstat-new")
	for _, p := range []string{registered, running} {
		if err := os.WriteFile(p, []byte("bin"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	oldTime := time.Date(2026, 7, 16, 6, 0, 0, 0, time.UTC)
	newTime := time.Date(2026, 8, 26, 12, 0, 0, 0, time.UTC)
	if err := os.Chtimes(registered, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(running, newTime, newTime); err != nil {
		t.Fatal(err)
	}
	runningInfo, err := os.Stat(running)
	if err != nil {
		t.Fatal(err)
	}

	st := buildHookCommandStatus(registered+" hook", runningInfo)
	if !st.Exists || !st.Executable {
		t.Fatalf("Exists/Executable = %v/%v, want true/true: %+v", st.Exists, st.Executable, st)
	}
	if st.SameAsRunning {
		t.Fatal("SameAsRunning = true, want false: these are two distinct files")
	}
	if !st.OlderThanRunning {
		t.Fatalf("OlderThanRunning = false, want true: registered mtime %v predates running mtime %v", oldTime, newTime)
	}
	if want := int64(newTime.Sub(oldTime).Seconds()); st.AgeDeltaSeconds != want {
		t.Errorf("AgeDeltaSeconds = %d, want %d", st.AgeDeltaSeconds, want)
	}
}

// TestBuildHookCommandStatusSameAsRunning covers the healthy case: the
// registered path stats to the same file as the running binary.
func TestBuildHookCommandStatusSameAsRunning(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "projstat")
	if err := os.WriteFile(bin, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(bin)
	if err != nil {
		t.Fatal(err)
	}

	st := buildHookCommandStatus(bin+" hook", info)
	if !st.SameAsRunning {
		t.Fatal("SameAsRunning = false, want true: registered path resolves to the running binary's own file")
	}
	if st.OlderThanRunning {
		t.Error("OlderThanRunning = true, want false for the same file")
	}
}

// TestBuildEventLogStatusWithSegments covers a state home with a populated
// events directory: segment/event counts and the most recent event's age
// must be reported.
func TestBuildEventLogStatusWithSegments(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PROJSTAT_HOME", home)
	dir := filepath.Join(home, "events")

	now := time.Date(2026, 8, 26, 12, 0, 0, 0, time.UTC)
	older := event.Event{V: event.SchemaVersion, Ev: event.EvSessionStart, TS: now.Add(-2 * time.Hour).Unix(), SID: "s1"}
	newest := event.Event{V: event.SchemaVersion, Ev: event.EvStop, TS: now.Add(-10 * time.Minute).Unix(), SID: "s1"}
	if err := eventstore.Append(dir, older); err != nil {
		t.Fatal(err)
	}
	if err := eventstore.Append(dir, newest); err != nil {
		t.Fatal(err)
	}

	st := buildEventLogStatus(now)
	if !st.EventsDirExists {
		t.Fatal("EventsDirExists = false, want true")
	}
	if st.SegmentCount < 1 {
		t.Errorf("SegmentCount = %d, want at least 1", st.SegmentCount)
	}
	if st.EventCount != 2 {
		t.Errorf("EventCount = %d, want 2", st.EventCount)
	}
	if st.LastEventUnix != newest.TS {
		t.Errorf("LastEventUnix = %d, want %d (the more recent of the two events)", st.LastEventUnix, newest.TS)
	}
	if want := int64(10 * 60); st.LastEventAgoSeconds != want {
		t.Errorf("LastEventAgoSeconds = %d, want %d", st.LastEventAgoSeconds, want)
	}
}

// TestBuildEventLogStatusWithoutEvents covers the state home this task was
// filed about: PROJSTAT_HOME resolves, but nothing has ever created the
// events directory because the hook has never fired successfully.
func TestBuildEventLogStatusWithoutEvents(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PROJSTAT_HOME", home)

	st := buildEventLogStatus(time.Now())
	if st.EventsDirExists {
		t.Fatal("EventsDirExists = true, want false: nothing has ever created it")
	}
	if st.EventCount != 0 || st.SegmentCount != 0 {
		t.Errorf("EventCount/SegmentCount = %d/%d, want 0/0", st.EventCount, st.SegmentCount)
	}
	if st.LastEventUnix != 0 {
		t.Errorf("LastEventUnix = %d, want 0 (no events)", st.LastEventUnix)
	}
	if st.StateHome == "" {
		t.Error("StateHome is empty, want PROJSTAT_HOME reflected even when the events dir is missing")
	}
}

// TestHooksStatusFindingFiresOnlyWhenRegisteredAndZeroEvents covers item 5:
// the one-sentence combination check must fire exactly when hooks are
// registered AND zero events have ever been recorded, never otherwise.
func TestHooksStatusFindingFiresOnlyWhenRegisteredAndZeroEvents(t *testing.T) {
	cases := []struct {
		name       string
		registered int
		eventCount int
		wantEmpty  bool
	}{
		{"registered, zero events", 8, 0, false},
		{"registered, has events", 8, 3, true},
		{"not registered, zero events", 0, 0, true},
		{"not registered, has events (should not happen, still must not fire)", 0, 3, true},
	}
	for _, c := range cases {
		rep := hooksStatusReport{Registered: c.registered, EventLog: eventLogStatus{EventCount: c.eventCount}}
		got := hooksStatusFinding(rep)
		if c.wantEmpty && got != "" {
			t.Errorf("%s: finding = %q, want empty", c.name, got)
		}
		if !c.wantEmpty && got == "" {
			t.Errorf("%s: finding is empty, want the combination sentence", c.name)
		}
	}
}

// TestHooksStatusFindingNamesTheRegisteredBinaryAndCount covers the content
// of the finding sentence, not just whether it fires: it must mention the
// registered count and the specific binary path so a reader is not left to
// go find that information elsewhere.
func TestHooksStatusFindingNamesTheRegisteredBinaryAndCount(t *testing.T) {
	rep := hooksStatusReport{
		Registered: 8,
		EventLog:   eventLogStatus{EventCount: 0},
		Commands: []hookCommandStatus{{
			Path: "/path/to/projstat", Exists: true, OlderThanRunning: true, AgeDeltaSeconds: 3600 * 24 * 41,
		}},
	}
	got := hooksStatusFinding(rep)
	if !strings.Contains(got, "8") {
		t.Errorf("finding = %q, want it to mention the registered count (8)", got)
	}
	if !strings.Contains(got, "/path/to/projstat") {
		t.Errorf("finding = %q, want it to name the registered binary", got)
	}
}

// TestRunHooksStatusReportsRegisteredButNoEvents is the end-to-end shape of
// the real failure this task was filed about: registered, older than the
// running binary, and the events directory was never created.
func TestRunHooksStatusReportsRegisteredButNoEvents(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, "settings.json")

	registeredBin := filepath.Join(dir, "projstat")
	if err := os.WriteFile(registeredBin, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	old := time.Date(2026, 7, 16, 6, 0, 0, 0, time.UTC)
	if err := os.Chtimes(registeredBin, old, old); err != nil {
		t.Fatal(err)
	}
	next, err := hooksetup.Merge([]byte(`{}`), registeredBin)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, next, 0o644); err != nil {
		t.Fatal(err)
	}

	home := t.TempDir()
	t.Setenv("PROJSTAT_HOME", home) // events dir deliberately never created

	var out, errb bytes.Buffer
	if code := runHooks([]string{"status", "--settings=" + settings}, &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	text := out.String()
	if !strings.Contains(text, "フックは導入済みです") {
		t.Errorf("output missing the unchanged registration line:\n%s", text)
	}
	if !strings.Contains(text, "一度も記録されていません") {
		t.Errorf("output missing the registered-but-zero-events finding:\n%s", text)
	}
	if !strings.Contains(text, registeredBin) {
		t.Errorf("output missing the registered command path:\n%s", text)
	}
}

// TestRunHooksStatusJSON covers --json: the report must decode and carry the
// same facts the text renderer shows.
func TestRunHooksStatusJSON(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, "settings.json")
	registeredBin := filepath.Join(dir, "projstat")
	if err := os.WriteFile(registeredBin, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	next, err := hooksetup.Merge([]byte(`{}`), registeredBin)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, next, 0o644); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("PROJSTAT_HOME", home)

	var out, errb bytes.Buffer
	if code := runHooks([]string{"status", "--settings=" + settings, "--json"}, &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	var rep hooksStatusReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out.String())
	}
	if rep.Registered == 0 {
		t.Fatal("Registered = 0, want the merged entries counted")
	}
	if len(rep.Commands) != 1 || rep.Commands[0].Path != registeredBin {
		t.Fatalf("Commands = %+v, want exactly one entry for %q", rep.Commands, registeredBin)
	}
	if rep.Finding == "" {
		t.Error("Finding is empty, want the registered-but-zero-events sentence")
	}
}

// TestRunHooksStatusZeroRegisteredKeepsOriginalWording guards the
// requirement to not change the existing "not installed" wording: it must
// still be the first thing printed, verbatim, and the new registered/events
// finding must not fire when nothing is registered.
func TestRunHooksStatusZeroRegisteredKeepsOriginalWording(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(settings, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("PROJSTAT_HOME", home)

	var out, errb bytes.Buffer
	if code := runHooks([]string{"status", "--settings=" + settings}, &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	wantPrefix := "フックは未導入です (" + settings + ")\n導入するには: projstat hooks install\n"
	if !strings.HasPrefix(out.String(), wantPrefix) {
		t.Fatalf("output = %q, want it to start with the unchanged wording %q", out.String(), wantPrefix)
	}
	if strings.Contains(out.String(), "一度も記録されていません") {
		t.Error("output fires the registered-but-zero-events finding even though nothing is registered")
	}
}

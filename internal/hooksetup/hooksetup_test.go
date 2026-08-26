package hooksetup

import (
	"encoding/json"
	"strings"
	"testing"
)

// 実在する settings.json を模す。"if" は公式スキーマに無いキーで、
// 型付き struct で往復すると脱落する。ここが本タスクの核心。
const existing = `{
  "model": "opus",
  "permissions": { "deny": ["Bash(git push --force*)"] },
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "Bash",
        "if": "Bash(git *)",
        "hooks": [{ "type": "command", "command": "~/.claude/hooks/git-push-guard.sh" }]
      }
    ],
    "StopFailure": [
      { "hooks": [{ "type": "command", "command": "~/.claude/hooks/agent-watchdog.sh" }] }
    ]
  }
}`

func TestMergePreservesUnknownKeysOfForeignEntries(t *testing.T) {
	out, err := Merge([]byte(existing), "projstat")
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if !strings.Contains(string(out), `"if"`) {
		t.Fatalf("the \"if\" key was dropped; the user's git guard no longer applies conditionally:\n%s", out)
	}
	if !strings.Contains(string(out), "git-push-guard.sh") {
		t.Fatalf("an existing foreign hook was destroyed:\n%s", out)
	}
	if !strings.Contains(string(out), "agent-watchdog.sh") {
		t.Fatalf("an existing StopFailure hook was destroyed:\n%s", out)
	}
	if !strings.Contains(string(out), `"model": "opus"`) && !strings.Contains(string(out), `"model":"opus"`) {
		t.Fatalf("unrelated top-level settings were destroyed:\n%s", out)
	}
}

func TestMergeAddsOurEntries(t *testing.T) {
	out, err := Merge([]byte(existing), "projstat")
	if err != nil {
		t.Fatal(err)
	}
	if n := Installed(out); n != 11 {
		t.Fatalf("Installed = %d, want 11:\n%s", n, out)
	}
	// Notification の4種は command 文字列末尾の --mtype= で区別される。
	for _, m := range []string{"permission_prompt", "idle_prompt", "agent_needs_input", "elicitation_dialog"} {
		if !strings.Contains(string(out), m) {
			t.Fatalf("missing Notification matcher %q:\n%s", m, out)
		}
	}
	// The fix itself: no separate "args" array, no "async" field. Every
	// working hook in the file uses shell form and runs synchronously.
	if strings.Contains(string(out), `"args"`) {
		t.Fatalf("\"args\" must not appear; arguments belong inside \"command\":\n%s", out)
	}
	if strings.Contains(string(out), `"async"`) {
		t.Fatalf("\"async\" must not appear; our hooks run synchronously like every other working hook:\n%s", out)
	}
	// Every entry carries "matcher", "" included, never omitted.
	if !strings.Contains(string(out), `"matcher": ""`) && !strings.Contains(string(out), `"matcher":""`) {
		t.Fatalf("events with no matcher must still emit \"matcher\": \"\" explicitly:\n%s", out)
	}
}

// TestEntryCommandsAreShellForm is the actual fix, checked precisely: every
// entry folds its --event/--mtype flags into the "command" string itself
// (shell form, like every other working hook in the file), carries an
// explicit "matcher" ("" for the events that don't discriminate by one),
// and drops "args"/"async" entirely.
func TestEntryCommandsAreShellForm(t *testing.T) {
	b, err := DesiredJSON("/path/to/projstat")
	if err != nil {
		t.Fatal(err)
	}
	var top struct {
		Hooks map[string][]entry `json:"hooks"`
	}
	if err := json.Unmarshal(b, &top); err != nil {
		t.Fatal(err)
	}

	single := map[string]string{
		"SessionStart":     "/path/to/projstat hook --event=SessionStart",
		"UserPromptSubmit": "/path/to/projstat hook --event=UserPromptSubmit",
		"PreToolUse":       "/path/to/projstat hook --event=PreToolUse",
		"PostToolUse":      "/path/to/projstat hook --event=PostToolUse",
		"Stop":             "/path/to/projstat hook --event=Stop",
		"StopFailure":      "/path/to/projstat hook --event=StopFailure",
		"SessionEnd":       "/path/to/projstat hook --event=SessionEnd",
	}
	for ev, want := range single {
		entries := top.Hooks[ev]
		if len(entries) != 1 || len(entries[0].Hooks) != 1 {
			t.Fatalf("%s: got %+v, want exactly 1 entry with 1 hook", ev, entries)
		}
		if entries[0].Matcher != "" {
			t.Errorf("%s: matcher = %q, want \"\"", ev, entries[0].Matcher)
		}
		if got := entries[0].Hooks[0].Command; got != want {
			t.Errorf("%s: command = %q, want %q", ev, got, want)
		}
		if entries[0].Hooks[0].Timeout != 5 {
			t.Errorf("%s: timeout = %d, want 5", ev, entries[0].Hooks[0].Timeout)
		}
	}

	wantNotification := map[string]string{
		"permission_prompt":  "/path/to/projstat hook --event=Notification --mtype=permission_prompt",
		"idle_prompt":        "/path/to/projstat hook --event=Notification --mtype=idle_prompt",
		"agent_needs_input":  "/path/to/projstat hook --event=Notification --mtype=agent_needs_input",
		"elicitation_dialog": "/path/to/projstat hook --event=Notification --mtype=elicitation_dialog",
	}
	notif := top.Hooks["Notification"]
	if len(notif) != 4 {
		t.Fatalf("Notification: got %d entries, want 4", len(notif))
	}
	seen := map[string]bool{}
	for _, e := range notif {
		want, ok := wantNotification[e.Matcher]
		if !ok {
			t.Fatalf("unexpected Notification matcher %q", e.Matcher)
		}
		seen[e.Matcher] = true
		if len(e.Hooks) != 1 {
			t.Fatalf("Notification[%s]: got %d hooks, want 1", e.Matcher, len(e.Hooks))
		}
		if got := e.Hooks[0].Command; got != want {
			t.Errorf("Notification[%s]: command = %q, want %q", e.Matcher, got, want)
		}
	}
	for m := range wantNotification {
		if !seen[m] {
			t.Errorf("missing Notification matcher %q", m)
		}
	}
}

func TestMergeIsIdempotent(t *testing.T) {
	once, err := Merge([]byte(existing), "projstat")
	if err != nil {
		t.Fatal(err)
	}
	twice, err := Merge(once, "projstat")
	if err != nil {
		t.Fatal(err)
	}
	if Installed(twice) != 11 {
		t.Fatalf("re-running install duplicated entries: %d", Installed(twice))
	}
	var a, b any
	_ = json.Unmarshal(once, &a)
	_ = json.Unmarshal(twice, &b)
	if string(mustJSON(t, a)) != string(mustJSON(t, b)) {
		t.Fatal("merge is not idempotent")
	}
}

func TestRemoveLeavesForeignHooksAlone(t *testing.T) {
	merged, err := Merge([]byte(existing), "projstat")
	if err != nil {
		t.Fatal(err)
	}
	out, err := Remove(merged)
	if err != nil {
		t.Fatal(err)
	}
	if Installed(out) != 0 {
		t.Fatalf("uninstall left %d of our entries:\n%s", Installed(out), out)
	}
	if !strings.Contains(string(out), "git-push-guard.sh") || !strings.Contains(string(out), `"if"`) {
		t.Fatalf("uninstall destroyed a foreign hook:\n%s", out)
	}
	if !strings.Contains(string(out), "agent-watchdog.sh") {
		t.Fatalf("uninstall destroyed the watchdog hook:\n%s", out)
	}
}

// oldShapeExisting mirrors exactly what pre-fix hooksetup wrote: a separate
// "args" array, an always-present "async": true, and "matcher" omitted
// entirely for events that don't use one. This is the literal shape sitting
// in the user's real settings.json today, silently rejected by Claude Code,
// grafted next to the same two foreign hooks TestMerge*/TestRemove* above
// use. Merge/Remove must still recognize and correctly replace/uninstall it.
const oldShapeExisting = `{
  "model": "opus",
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "Bash",
        "if": "Bash(git *)",
        "hooks": [{ "type": "command", "command": "~/.claude/hooks/git-push-guard.sh" }]
      },
      {
        "hooks": [
          {
            "type": "command",
            "command": "/path/to/projstat hook",
            "args": ["--event=PreToolUse"],
            "async": true,
            "timeout": 5
          }
        ]
      }
    ],
    "StopFailure": [
      { "hooks": [{ "type": "command", "command": "~/.claude/hooks/agent-watchdog.sh" }] },
      {
        "hooks": [
          {
            "type": "command",
            "command": "/path/to/projstat hook",
            "args": ["--event=StopFailure"],
            "async": true,
            "timeout": 5
          }
        ]
      }
    ],
    "SessionStart": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "/path/to/projstat hook",
            "args": ["--event=SessionStart"],
            "async": true,
            "timeout": 5
          }
        ]
      }
    ],
    "Notification": [
      {
        "matcher": "permission_prompt",
        "hooks": [
          {
            "type": "command",
            "command": "/path/to/projstat hook",
            "args": ["--event=Notification", "--mtype=permission_prompt"],
            "async": true,
            "timeout": 5
          }
        ]
      }
    ]
  }
}`

func TestMergeReplacesOldShapeEntries(t *testing.T) {
	out, err := Merge([]byte(oldShapeExisting), "/path/to/projstat")
	if err != nil {
		t.Fatal(err)
	}
	if n := Installed(out); n != 11 {
		t.Fatalf("Installed = %d, want 11 (old-shape entries not replaced 1:1):\n%s", n, out)
	}
	if strings.Contains(string(out), `"args"`) {
		t.Fatalf("old-shape \"args\" key survived Merge:\n%s", out)
	}
	if strings.Contains(string(out), `"async"`) {
		t.Fatalf("old-shape \"async\" key survived Merge:\n%s", out)
	}
	if !strings.Contains(string(out), "git-push-guard.sh") || !strings.Contains(string(out), `"if"`) {
		t.Fatalf("a foreign PreToolUse entry sitting next to an old-shape one was destroyed:\n%s", out)
	}
	if !strings.Contains(string(out), "agent-watchdog.sh") {
		t.Fatalf("a foreign StopFailure entry sitting next to an old-shape one was destroyed:\n%s", out)
	}
	if !strings.Contains(string(out), `"model": "opus"`) && !strings.Contains(string(out), `"model":"opus"`) {
		t.Fatalf("unrelated top-level settings were destroyed:\n%s", out)
	}
}

func TestRemoveOldShapeEntries(t *testing.T) {
	out, err := Remove([]byte(oldShapeExisting))
	if err != nil {
		t.Fatal(err)
	}
	if n := Installed(out); n != 0 {
		t.Fatalf("Remove left %d old-shape entries behind:\n%s", n, out)
	}
	if !strings.Contains(string(out), "git-push-guard.sh") || !strings.Contains(string(out), `"if"`) {
		t.Fatalf("Remove destroyed a foreign PreToolUse entry sitting next to an old-shape one:\n%s", out)
	}
	if !strings.Contains(string(out), "agent-watchdog.sh") {
		t.Fatalf("Remove destroyed a foreign StopFailure entry sitting next to an old-shape one:\n%s", out)
	}
}

// TestIsOursRecognizesOldNewUnquotedAndNewQuotedShapes is the ownership-
// detection guarantee the shell-quoting change must not break: an existing
// entry, in any of these three shapes, must still be found by isOurs (and
// therefore by Installed/Merge/Remove), or a user's existing entries could
// never be replaced or uninstalled.
func TestIsOursRecognizesOldNewUnquotedAndNewQuotedShapes(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{
			name: "old shape: args+async, no matcher",
			raw:  `{"hooks":[{"type":"command","command":"/path/to/projstat hook","args":["--event=Stop"],"async":true,"timeout":5}]}`,
		},
		{
			name: "new shape: unquoted exe, args folded into command",
			raw:  `{"matcher":"","hooks":[{"type":"command","command":"/path/to/projstat hook --event=Stop","timeout":5}]}`,
		},
		{
			name: "new shape: single-quoted exe (path contains a space)",
			raw:  `{"matcher":"","hooks":[{"type":"command","command":"'/path with spaces/projstat' hook --event=Stop","timeout":5}]}`,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if !isOurs(json.RawMessage(c.raw)) {
				t.Fatalf("isOurs(%s) = false, want true", c.raw)
			}
		})
	}
}

// TestShellQuotingOfSpacedExecutable covers the end-to-end path: an
// executable path with a space must be quoted in the written command (an
// unquoted space would split the path into two shell words when Claude Code
// runs it), and that quoted command must still be found by
// Installed/RegisteredCommands/Remove.
func TestShellQuotingOfSpacedExecutable(t *testing.T) {
	exe := "/Users/kn/My Apps/projstat"
	out, err := Merge([]byte(`{}`), exe)
	if err != nil {
		t.Fatal(err)
	}
	if n := Installed(out); n != 11 {
		t.Fatalf("Installed = %d, want 11 for a spaced executable path:\n%s", n, out)
	}
	wantQuoted := `'` + exe + `' hook --event=Stop`
	if !strings.Contains(string(out), wantQuoted) {
		t.Fatalf("spaced executable path was not single-quoted in the written command (want to find %q):\n%s", wantQuoted, out)
	}
	cmds := RegisteredCommands(out)
	if len(cmds) != 1 || cmds[0] != exe+" hook" {
		t.Fatalf("RegisteredCommands = %v, want exactly [%q] (unquoted, arguments stripped)", cmds, exe+" hook")
	}
	removed, err := Remove(out)
	if err != nil {
		t.Fatal(err)
	}
	if n := Installed(removed); n != 0 {
		t.Fatalf("Remove left %d quoted entries behind:\n%s", n, removed)
	}
}

func TestMergeIntoEmptySettings(t *testing.T) {
	out, err := Merge([]byte(`{}`), "projstat")
	if err != nil {
		t.Fatal(err)
	}
	if Installed(out) != 11 {
		t.Fatalf("Installed = %d, want 11", Installed(out))
	}
	if !json.Valid(out) {
		t.Fatal("output is not valid JSON")
	}
}

// TestRegisteredCommandsAfterMerge covers the reader `hooks status` builds
// on: after Merge, every one of our entries shares the same command string
// ("projstat hook" here), so RegisteredCommands must dedupe down to exactly
// one, and it must ignore the foreign entries.
func TestRegisteredCommandsAfterMerge(t *testing.T) {
	out, err := Merge([]byte(existing), "projstat")
	if err != nil {
		t.Fatal(err)
	}
	cmds := RegisteredCommands(out)
	if len(cmds) != 1 {
		t.Fatalf("RegisteredCommands = %v, want exactly 1 (all 11 entries share one command)", cmds)
	}
	if cmds[0] != "projstat hook" {
		t.Fatalf("RegisteredCommands[0] = %q, want %q", cmds[0], "projstat hook")
	}
	for _, c := range cmds {
		if strings.Contains(c, "guard.sh") || strings.Contains(c, "watchdog.sh") {
			t.Fatalf("RegisteredCommands leaked a foreign entry: %v", cmds)
		}
	}
}

// TestRegisteredCommandsEmptyWhenNothingInstalled covers the "not installed"
// state `hooks status` also has to report on.
func TestRegisteredCommandsEmptyWhenNothingInstalled(t *testing.T) {
	if cmds := RegisteredCommands([]byte(`{}`)); len(cmds) != 0 {
		t.Fatalf("RegisteredCommands = %v, want empty for settings with no hooks block", cmds)
	}
	if cmds := RegisteredCommands([]byte(existing)); len(cmds) != 0 {
		t.Fatalf("RegisteredCommands = %v, want empty: %s has only foreign entries", cmds, "existing")
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

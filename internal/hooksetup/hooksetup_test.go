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
	// Notification の4種は args で区別される。command 文字列だけでは重複排除される。
	for _, m := range []string{"permission_prompt", "idle_prompt", "agent_needs_input", "elicitation_dialog"} {
		if !strings.Contains(string(out), m) {
			t.Fatalf("missing Notification matcher %q:\n%s", m, out)
		}
	}
	if !strings.Contains(string(out), `"async": true`) && !strings.Contains(string(out), `"async":true`) {
		t.Fatalf("hooks must be async so they never block Claude:\n%s", out)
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

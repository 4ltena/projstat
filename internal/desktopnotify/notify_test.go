package desktopnotify

import (
	"strings"
	"testing"
)

func TestCommandDarwinEscapesQuotesAndBackslashes(t *testing.T) {
	n := Notification{
		Title: `Webs/foo`,
		Body:  `he said "done" \ ok`,
		Sound: "Glass",
	}
	name, args, ok := Command("darwin", n, "")
	if !ok || name != "osascript" {
		t.Fatalf("got %q %v ok=%v", name, args, ok)
	}
	script := strings.Join(args, " ")
	// AppleScript の文字列内では " と \ をエスケープする必要がある。
	if strings.Contains(script, `said "done"`) {
		t.Fatalf("unescaped double quote would make osascript fail to parse: %s", script)
	}
	if !strings.Contains(script, `\"done\"`) {
		t.Fatalf("want escaped quotes in: %s", script)
	}
	if !strings.Contains(script, `\\`) {
		t.Fatalf("want escaped backslash in: %s", script)
	}
	if !strings.Contains(script, `sound name "Glass"`) {
		t.Fatalf("want sound clause in: %s", script)
	}
}

func TestCommandDarwinOmitsSoundWhenEmpty(t *testing.T) {
	_, args, _ := Command("darwin", Notification{Title: "t", Body: "b"}, "")
	if strings.Contains(strings.Join(args, " "), "sound name") {
		t.Fatalf("empty sound must not emit a sound clause: %v", args)
	}
}

func TestCommandLinuxUsesNotifySend(t *testing.T) {
	name, args, ok := Command("linux", Notification{Title: "t", Body: "b"}, "")
	if !ok || name != "notify-send" {
		t.Fatalf("got %q %v ok=%v", name, args, ok)
	}
	if args[len(args)-2] != "t" || args[len(args)-1] != "b" {
		t.Fatalf("title and body must be passed as separate argv entries, not interpolated: %v", args)
	}
}

func TestCommandCustomDoesNotInterpolateIntoTheShellString(t *testing.T) {
	// Body carries a line of Claude's own reply. If it were substituted into the
	// command string, this payload would run `touch /tmp/pwned` in the user's shell.
	evil := Notification{
		Title: "proj",
		Body:  `x"; touch /tmp/pwned; echo "`,
	}
	name, args, ok := Command("darwin", evil, `ntfy publish mytopic "$PROJSTAT_TITLE: $PROJSTAT_BODY"`)
	if !ok || name != "sh" || args[0] != "-c" {
		t.Fatalf("got %q %v ok=%v", name, args, ok)
	}
	if strings.Contains(args[1], "touch /tmp/pwned") {
		t.Fatalf("notification text was interpolated into the shell command: %s", args[1])
	}
	if !strings.Contains(args[1], "$PROJSTAT_BODY") {
		t.Fatalf("the command must be passed through untouched: %s", args[1])
	}
}

func TestEnvCarriesTheText(t *testing.T) {
	env := Env(Notification{Title: "T", Body: "B", Sound: "Glass"})
	want := map[string]bool{"PROJSTAT_TITLE=T": false, "PROJSTAT_BODY=B": false, "PROJSTAT_SOUND=Glass": false}
	for _, e := range env {
		if _, ok := want[e]; ok {
			want[e] = true
		}
	}
	for k, seen := range want {
		if !seen {
			t.Fatalf("missing %q in %v", k, env)
		}
	}
}

func TestCommandUnknownOSIsNotAnError(t *testing.T) {
	if _, _, ok := Command("plan9", Notification{Title: "t", Body: "b"}, ""); ok {
		t.Fatal("an unsupported OS should report ok=false, not fabricate a command")
	}
}

package cmuxlink

import (
	"reflect"
	"strings"
	"testing"
)

// TestOpenArgs pins the bare global-invocation shape (`cmux <path>`, no
// subcommand) rather than the `open` subcommand — see OpenArgs' own doc
// comment for why `cmux open <path>` (what an earlier draft of this test
// expected) is the wrong tool: verified against a real `cmux open --help`,
// that subcommand opens file/URL preview tabs in the currently focused pane,
// not a workspace.
func TestOpenArgs(t *testing.T) {
	got := OpenArgs("/Users/kn/File/projects/tools/projstat")
	want := []string{"/Users/kn/File/projects/tools/projstat"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestSelectArgsTargetsTheWorkspaceFlag(t *testing.T) {
	got := SelectArgs("workspace:2")
	want := []string{"select-workspace", "--workspace", "workspace:2"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// TestNewWorkspaceArgsCreatesTheTwoPaneShape pins one atomic --layout call
// rather than a new-workspace/new-split pair — see NewWorkspaceArgs' own doc
// comment for why the two-command shape an earlier draft of this test
// expected cannot work against a real cmux: `new-split` has no --command
// flag, and even if it did, a second `cmux` process call has no way to
// target the workspace the first call just created.
func TestNewWorkspaceArgsCreatesTheTwoPaneShape(t *testing.T) {
	got := NewWorkspaceArgs("/p/tools/projstat", "projstat")
	if len(got) != 1 {
		t.Fatalf("got %d commands, want 1 (one atomic new-workspace --layout call)", len(got))
	}
	cmd := got[0]
	if cmd[0] != "new-workspace" {
		t.Errorf("command = %v, want new-workspace", cmd)
	}
	if !contains(cmd, "--cwd") || !contains(cmd, "/p/tools/projstat") {
		t.Errorf("command lacks the cwd: %v", cmd)
	}
	if !contains(cmd, "--focus") || !contains(cmd, "true") {
		t.Errorf("command does not focus the new workspace, so O would not land the user there: %v", cmd)
	}
	layout := lastArg(cmd)
	if !strings.Contains(layout, "claude") || !strings.Contains(layout, "lazygit") {
		t.Errorf("layout is missing an agent or lazygit: %v", layout)
	}
	if strings.Index(layout, "claude") > strings.Index(layout, "lazygit") {
		t.Errorf("lazygit must be the right-hand (second) pane, agent left: %v", layout)
	}
}

func TestResumeArgsPassesTheIDAsItsOwnArgument(t *testing.T) {
	got, err := ResumeArgs("/p/tools/projstat", "claude", "abc-123")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(got, " ")
	if !strings.Contains(joined, "abc-123") {
		t.Errorf("the id is missing: %v", got)
	}
	for _, a := range got {
		if strings.Contains(a, ";") || strings.Contains(a, "&&") || strings.Contains(a, "$(") {
			t.Errorf("argument %q looks like a shell fragment; ids must not be concatenated into one", a)
		}
	}
}

func TestResumeArgsRejectsAnIDThatCouldLookLikeAFlag(t *testing.T) {
	if _, err := ResumeArgs("/p", "claude", "-rf"); err == nil {
		t.Error("an id starting with - must be refused")
	}
}

func TestResumeArgsRejectsAnIDWithShellMetacharacters(t *testing.T) {
	for _, id := range []string{"a;rm -rf /", "a$(whoami)", "a`id`", "a b"} {
		if _, err := ResumeArgs("/p", "claude", id); err == nil {
			t.Errorf("id %q must be refused", id)
		}
	}
}

func TestResumeArgsRejectsAnUnknownEngine(t *testing.T) {
	if _, err := ResumeArgs("/p", "bash", "abc"); err == nil {
		t.Error("only claude and codex are resumable")
	}
}

func TestResumeArgsAcceptsCodex(t *testing.T) {
	got, err := ResumeArgs("/p", "codex", "abc-123")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(got, " "), "codex") {
		t.Errorf("got %v", got)
	}
}

func contains(args []string, want string) bool {
	for _, a := range args {
		if a == want || strings.Contains(a, want) {
			return true
		}
	}
	return false
}

func lastArg(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[len(args)-1]
}

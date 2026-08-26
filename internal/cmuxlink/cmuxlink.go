// Package cmuxlink builds the cmux commands the board shells out to.
//
// The board owns no processes of its own. Opening an agent or a shell is
// cmux's job, and this package is the whole of the boundary between them:
// build an argument list, hand it to cmux, nothing more.
//
// Building the argument list and running it are kept apart on purpose so the
// argument list can be tested without a cmux on the machine at all — Run is
// the one function in this file a test must never call.
package cmuxlink

import (
	"fmt"
	"os"
	"os/exec"

	"github.com/4ltena/projstat/internal/term"
)

// resumeCommand is the shell line each engine resumes with, sent to the new
// workspace's pane the same way cmux's own --command flag always works:
// "text+Enter", typed into that pane's shell, not argv handed to a spawned
// process. That is a real constraint of cmux's own interface (new-workspace
// --command takes exactly one string, never a list), so the conversation id
// cannot be its own argv element the way internal/term.BuildArgv's "$1" is —
// there is no argv boundary here to put it on the far side of.
//
// What the id does not do is appear as literal text inside this line at
// all: ResumeArgs carries it instead through --env (its own, separate argv
// element to the cmux process itself — see ResumeArgs), and this line only
// ever references $PROJSTAT_RESUME_ID, double-quoted. A shell expanding a
// double-quoted variable substitutes its value as one opaque string without
// re-tokenizing it, so whatever the id contains cannot be re-parsed as shell
// syntax — the same property internal/term.BuildArgv's "$1" gets from being
// a positional parameter, reached by a different route because cmux's own
// --command has no positional-parameter mechanism to hand it. term.ValidID
// is checked first regardless, as real defence in depth: see ResumeArgs.
var resumeCommand = map[string]string{
	"claude": `exec claude --resume "$PROJSTAT_RESUME_ID"`,
	"codex":  `exec codex resume "$PROJSTAT_RESUME_ID"`,
}

// Available reports whether cmux is on PATH. When it is not, the board hides
// every cmux binding rather than failing at press time — see the caller's
// own doc comment on why an absent key is never merely disabled.
func Available() bool {
	_, err := exec.LookPath("cmux")
	return err == nil
}

// SelfWorkspaceID is the workspace the board itself runs in. cmux injects it
// into every terminal it owns, so the board can read where it lives without
// asking cmux anything — the property the board-must-not-focus-its-own-
// workspace rule depends on.
func SelfWorkspaceID() string { return os.Getenv("CMUX_WORKSPACE_ID") }

// OpenArgs is cmux's own global "open a path" invocation: `cmux <path>`,
// with no subcommand keyword at all.
//
// This is deliberately not the `open` subcommand (`cmux open <path>`):
// verified against a real cmux install (`cmux open --help`), that
// subcommand opens files, directories, and URLs as preview tabs inside
// whichever pane already has focus — it has nothing to do with workspaces.
// The bare-path form is documented separately, in cmux's own CLI contract,
// as "Open a directory ... through the app's file-open path, without
// requiring control-socket access" — the one invocation actually meant to
// land a directory in its own workspace, launching cmux itself if it is not
// even running yet. See this task's own report for the full discrepancy
// against the brief this package was built from.
func OpenArgs(absPath string) []string { return []string{absPath} }

// SelectArgs focuses an existing workspace by id.
func SelectArgs(workspaceID string) []string {
	return []string{"select-workspace", "--workspace", workspaceID}
}

// NewWorkspaceArgs builds the command that produces the project layout this
// user runs everywhere else: an agent on the left, lazygit on the right.
//
// This is one command, not two. `cmux new-split` (verified against a real
// install) has no --command flag at all — it can only split a pane, never
// start anything in it — and even if it could, a second, separate `cmux`
// process call has no way to target the workspace the first call just
// created: new-split's own --workspace defaults to $CMUX_WORKSPACE_ID, which
// is this board's own workspace, fixed in its environment at launch, not
// whatever new-workspace just made. --layout builds both panes in the one
// call new-workspace itself makes, which is also what --focus true is for:
// new-workspace defaults to *not* focusing what it creates, and "O" exists
// so the user lands there.
func NewWorkspaceArgs(absPath, name string) [][]string {
	layout := fmt.Sprintf(
		`{"direction":"horizontal","split":0.5,"children":[{"pane":{"surfaces":[{"type":"terminal","command":%q}]}},{"pane":{"surfaces":[{"type":"terminal","command":%q}]}}]}`,
		"claude", "lazygit",
	)
	return [][]string{
		{"new-workspace", "--cwd", absPath, "--name", name, "--focus", "true", "--layout", layout},
	}
}

// ResumeArgs builds the command that reopens one past conversation in a new
// workspace at absPath.
//
// The id is validated with internal/term's own ValidID before it touches
// anything else — the same shape internal/term/command.go already validates
// a resumed session's id against for projstat's own embedded terminal, and
// the same reasoning: the leading-dash rejection stops an id from being read
// as a flag by whatever ends up parsing it, and the rest of the alphabet
// contains nothing a POSIX shell treats specially even unquoted. Reused
// directly, not copied, so the two validators cannot drift apart.
func ResumeArgs(absPath, engine, conversationID string) ([]string, error) {
	cmd, ok := resumeCommand[engine]
	if !ok {
		return nil, fmt.Errorf("cmuxlink: cannot resume engine %q", engine)
	}
	if !term.ValidID(conversationID) {
		return nil, fmt.Errorf("cmuxlink: refusing conversation id %q", conversationID)
	}
	return []string{
		"new-workspace",
		"--cwd", absPath,
		"--focus", "true",
		"--env", "PROJSTAT_RESUME_ID=" + conversationID,
		"--command", cmd,
	}, nil
}

// Run executes one cmux command. Tests must never call this — see the
// package doc comment.
func Run(args []string) error {
	out, err := exec.Command("cmux", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("cmux %v: %w: %s", args, err, out)
	}
	return nil
}

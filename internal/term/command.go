// Package term runs project shells behind a PTY.
//
// This is the first layer in projstat that starts a process. Everything else
// reads. Treat every input that reaches an argv as hostile.
package term

import (
	"errors"
	"os"
	"regexp"
)

type Engine string

const (
	EngineShell  Engine = "shell"
	EngineClaude Engine = "claude"
	EngineCodex  Engine = "codex"
)

var (
	ErrBadEngine = errors.New("term: unknown engine")
	ErrBadID     = errors.New("term: invalid session id")
)

// idRe is the second line of defence. The first is that the ID arrives as a
// positional parameter and is never interpolated into the script.
//
// The leading character may not be a dash, and that rule carries its own weight.
// Passing the ID as "$1" stops the *shell* from reparsing it, but it does not
// stop the *program* from doing so: `claude --resume [value]` takes an optional
// value, so an argument that begins with a dash is read as a new flag rather
// than as the flag's value. An ID of "--dangerously-skip-permissions" would
// therefore arrive as exactly that option. `codex resume` parses the same way.
// Real session IDs are UUIDs and never begin with a dash, so nothing is lost.
//
// Go's `$` is end-of-text, not end-of-line, so an ID ending in a newline cannot
// slip through — but only because the m flag is off. Do not add it.
var idRe = regexp.MustCompile(`^[A-Za-z0-9._][A-Za-z0-9._-]{0,127}$`)

func ValidID(id string) bool { return idRe.MatchString(id) }

// Shell picks the login shell. Going through it is what puts `claude` on PATH:
// a projstat started from launchd or the Finder inherits almost none.
func Shell() string {
	if s := os.Getenv("SHELL"); s != "" {
		return s
	}
	if _, err := os.Stat("/bin/zsh"); err == nil {
		return "/bin/zsh"
	}
	return "/bin/sh"
}

// BuildArgv returns the full argv for one terminal.
//
// The session ID is passed as $1, never spliced into the script. `sh -c script
// name arg` binds $0=name and $1=arg, so whatever the ID contains, the shell
// does not reparse it. String interpolation here would be a remote code
// execution bug with the ID as the vector — the same reasoning that keeps
// notify_cmd's title and body in environment variables.
func BuildArgv(shell string, engine Engine, sessionID string) ([]string, error) {
	if sessionID != "" && !ValidID(sessionID) {
		return nil, ErrBadID
	}
	switch engine {
	case EngineShell:
		return []string{shell, "-l"}, nil
	case EngineClaude:
		if sessionID == "" {
			return []string{shell, "-lc", "exec claude"}, nil
		}
		return []string{shell, "-lc", `exec claude --resume "$1"`, "projstat", sessionID}, nil
	case EngineCodex:
		if sessionID == "" {
			return []string{shell, "-lc", "exec codex"}, nil
		}
		return []string{shell, "-lc", `exec codex resume "$1"`, "projstat", sessionID}, nil
	default:
		return nil, ErrBadEngine
	}
}

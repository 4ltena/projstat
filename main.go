// Command projstat scans the projects directory, classifies each project's
// stage, and runs the TUI dashboard by default (or one of its other
// subcommands: tui, server, health, classify, audit, sessions, hooks,
// purge, hook).
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
)

func main() {
	// Subcommands are dispatched before any flag parsing: the hook must never
	// take another subcommand's code path, and no subcommand's flags are
	// another's.
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "hook":
			// Always exit 0. See runHook.
			os.Exit(runHook(os.Args[2:], os.Stdin, os.Stderr))
		case "hooks":
			os.Exit(runHooks(os.Args[2:], os.Stdout, os.Stderr))
		case "purge":
			os.Exit(runPurge(os.Args[2:], os.Stdout, os.Stderr))
		case "sessions":
			os.Exit(runSessions(os.Args[2:], os.Stdout, os.Stderr))
		case "classify":
			os.Exit(runClassify(os.Args[2:], os.Stdout, os.Stderr))
		case "health":
			os.Exit(runHealth(os.Args[2:], os.Stdout, os.Stderr))
		case "audit":
			os.Exit(runAudit(os.Args[2:], os.Stdout, os.Stderr))
		case "tui":
			os.Exit(runTUI(os.Args[2:], os.Stdout, os.Stderr))
		case "server":
			os.Exit(runServer(os.Args[2:], os.Stdout, os.Stderr))
		case "-v", "-version", "--version":
			fmt.Println(versionString())
			os.Exit(0)
		}
	}

	// No recognized subcommand: the TUI is what a bare `projstat` opens now.
	// The dashboard server that used to run here moved behind the explicit
	// `projstat server` subcommand (see server_cmd.go's own doc comment).
	// runTUI parses -root/-no-cmux itself from whatever args followed, so
	// `projstat`, `projstat -root X`, and `projstat -no-cmux` all reach it
	// the same way every other subcommand's own flags reach it.
	os.Exit(runTUI(os.Args[1:], os.Stdout, os.Stderr))
}

// mustResolveRoot applies precedence -root > PROJSTAT_ROOT > build-layout
// heuristic, and refuses to auto-scan the home directory when the root was not
// set explicitly (avoids generating projects.toml across $HOME for a downloaded
// or `go install`ed binary).
//
// Shared by every subcommand that scans a projects root (runTUI, runServer,
// runHealth, and friends) — not moved alongside runServer into
// server_cmd.go because it is not server-specific.
func mustResolveRoot(flagRoot string) string {
	exeDir := ""
	if exe, err := os.Executable(); err == nil {
		exeDir = filepath.Dir(exe)
	}
	cwd, _ := os.Getwd()
	root, explicit := resolveRootChoice(flagRoot, os.Getenv("PROJSTAT_ROOT"), exeDir, cwd)
	if !explicit {
		if home, err := os.UserHomeDir(); err == nil && home != "" &&
			filepath.Clean(root) == filepath.Clean(home) {
			log.Fatalf("projstat: refusing to auto-scan your home directory (%s).\n"+
				"Pass -root <projects-dir> or set PROJSTAT_ROOT to the directory that holds your projects.", home)
		}
	}
	return root
}

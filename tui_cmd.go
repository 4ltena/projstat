package main

import (
	"flag"
	"fmt"
	"io"

	"github.com/4ltena/projstat/internal/tui"
)

// runTUI starts the terminal dashboard. It follows the same shape as
// runClassify and runAudit: parse our own flags, never touch the server's.
func runTUI(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("tui", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", "", "projects root directory to scan (overrides PROJSTAT_ROOT)")
	noCmux := fs.Bool("no-cmux", false, "do not offer the cmux integration even when cmux is on PATH")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	if err := tui.Run(tui.Options{Root: mustResolveRoot(*root), NoCmux: *noCmux}); err != nil {
		fmt.Fprintf(stderr, "projstat: %v\n", err)
		return 1
	}
	return 0
}

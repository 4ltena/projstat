package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"time"

	"github.com/4ltena/projstat/internal/config"
	"github.com/4ltena/projstat/internal/server"
)

// runClassify prints every project's verdict together with the evidence that
// produced it. It is a classification debugger that does not start a server.
func runClassify(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("classify", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print JSON")
	rootFlag := fs.String("root", "", "projects root directory")
	if err := fs.Parse(args); err != nil {
		return 1
	}

	root := mustResolveRoot(*rootFlag)
	cfg, err := config.Load(filepath.Join(root, "projects.toml"), root)
	if err != nil {
		fmt.Fprintf(stderr, "config: %v\n", err)
		return 1
	}

	projects := server.Build(cfg, root, time.Now().Unix())
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(projects); err != nil {
			fmt.Fprintf(stderr, "encode: %v\n", err)
			return 1
		}
		return 0
	}

	for _, p := range projects {
		s := p.Signals
		fmt.Fprintf(stdout, "%-32s %-9s %-6s  %s\n", p.Path, p.Stage, p.Confidence, p.SubStage)
		fmt.Fprintf(stdout, "   spec=%d plan=%d progress=%t %d/%d code=%t lang=%s branch=%s dirty=%t commits=%d lastCommit=%d\n",
			s.SpecCount, s.PlanCount, s.HasProgress, s.TasksComplete, s.TasksTotal,
			s.HasCode, s.Lang, s.Branch, s.Dirty, s.CommitCount, s.LastCommitUnix)
	}
	return 0
}

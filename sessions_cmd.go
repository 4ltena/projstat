package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"path/filepath"

	"github.com/4ltena/projstat/internal/config"
	"github.com/4ltena/projstat/internal/transcript"
)

// runSessions prints the transcript index. It exists so the index can be
// inspected without starting a server — the board is a bad debugger.
func runSessions(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("sessions", flag.ContinueOnError)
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

	claudeHome, codexHome := transcript.DefaultHomes()
	ix := transcript.New(claudeHome, codexHome)
	ix.Refresh(root, cfg.Projects)
	byProject := ix.ByProject(root, cfg.Projects)

	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(byProject); err != nil {
			fmt.Fprintf(stderr, "encode: %v\n", err)
			return 1
		}
		return 0
	}
	for _, p := range cfg.Projects {
		ss := byProject[p.Path]
		if len(ss) == 0 {
			continue
		}
		fmt.Fprintf(stdout, "%s (%d)\n", p.Path, len(ss))
		for _, s := range ss {
			mark := map[transcript.Attribution]string{
				transcript.AttrMoved:    " (移動)",
				transcript.AttrInferred: " (推定)",
			}[s.Attr]
			fmt.Fprintf(stdout, "  %-6s %s  %s  %s%s\n",
				s.Engine, s.UpdatedAt.Format("01-02 15:04"), s.ID, s.Title, mark)
		}
	}
	fmt.Fprintf(stdout, "\nunmapped: %d\n", ix.Unmapped())
	return 0
}

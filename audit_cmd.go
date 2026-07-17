package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/4ltena/projstat/internal/config"
)

// runAudit reports how configured projects and instruction-file discovery
// combine. It is deliberately read-only: unlike the old first-run path it
// never creates projects.toml.
func runAudit(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("audit", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print JSON")
	rootFlag := fs.String("root", "", "projects root directory")
	if err := fs.Parse(args); err != nil {
		return 1
	}

	root := mustResolveRoot(*rootFlag)
	_, report, inspectErr := config.Inspect(filepath.Join(root, "projects.toml"), root)

	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fmt.Fprintf(stderr, "encode: %v\n", err)
			return 1
		}
	} else {
		printAudit(stdout, report)
	}
	if inspectErr != nil {
		fmt.Fprintf(stderr, "audit: %v\n", inspectErr)
		return 1
	}
	return 0
}

func printAudit(w io.Writer, report config.AuditReport) {
	statuses := []struct {
		status config.AuditStatus
		title  string
	}{
		{config.AuditBoth, "configured + discovered"},
		{config.AuditDiscoveredOnly, "discovered only"},
		{config.AuditConfiguredOnly, "configured only"},
	}
	for _, group := range statuses {
		count := 0
		for _, item := range report.Items {
			if item.Status == group.status {
				count++
			}
		}
		fmt.Fprintf(w, "%s: %d\n", group.title, count)
		for _, item := range report.Items {
			if item.Status != group.status {
				continue
			}
			annotations := make([]string, 0, 3)
			if len(item.Markers) > 0 {
				annotations = append(annotations, strings.Join(item.Markers, ", "))
			}
			if item.Nested {
				annotations = append(annotations, "nested under "+item.Parent)
			}
			if !item.Exists {
				annotations = append(annotations, "missing")
			}
			if len(annotations) == 0 {
				fmt.Fprintf(w, "  %s\n", item.Path)
			} else {
				fmt.Fprintf(w, "  %s  [%s]\n", item.Path, strings.Join(annotations, "; "))
			}
			for _, warning := range item.Warnings {
				fmt.Fprintf(w, "    warning: %s\n", warning.String())
			}
		}
	}
	if len(report.Warnings) == 0 {
		return
	}
	fmt.Fprintf(w, "warnings: %d\n", len(report.Warnings))
	for _, warning := range report.Warnings {
		path := ""
		if warning.Path != "" {
			path = " " + warning.Path
		}
		fmt.Fprintf(w, "  %s%s: %s\n", warning.Code, path, warning.Message)
	}
}

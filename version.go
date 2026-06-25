package main

import (
	"fmt"
	"runtime"
	"runtime/debug"
)

// Set via -ldflags -X at build time (names match GoReleaser defaults).
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

// versionString returns a human-readable version line. When ldflags are absent
// (plain `go build` or `go install`), it falls back to build info embedded by
// the toolchain (Main.Version, vcs.revision, vcs.time).
func versionString() string {
	v, c, d := version, commit, date
	if v == "dev" {
		if bi, ok := debug.ReadBuildInfo(); ok {
			if bi.Main.Version != "" && bi.Main.Version != "(devel)" {
				v = bi.Main.Version
			}
			for _, s := range bi.Settings {
				switch s.Key {
				case "vcs.revision":
					if len(s.Value) >= 7 {
						c = s.Value[:7]
					} else if s.Value != "" {
						c = s.Value
					}
				case "vcs.time":
					if s.Value != "" {
						d = s.Value
					}
				}
			}
		}
	}
	return fmt.Sprintf("projstat %s (commit %s, built %s, %s %s/%s)",
		v, c, d, runtime.Version(), runtime.GOOS, runtime.GOARCH)
}

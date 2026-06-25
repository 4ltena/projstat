package scan

import (
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// GitInfo holds git-derived signals for a project directory.
type GitInfo struct {
	IsRepo         bool
	CommitCount    int
	LastCommitUnix int64
	Branch         string
	Dirty          bool
}

func git(dir string, args ...string) (string, bool) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(out)), true
}

// GitSignals collects git signals. A missing repo returns IsRepo=false with
// all other fields zero; the caller treats those as missing, not failing.
func GitSignals(dir string) GitInfo {
	var g GitInfo
	top, ok := git(dir, "rev-parse", "--show-toplevel")
	if !ok {
		return g
	}
	// Only count it as this project's repo if the toplevel is the dir itself.
	topEval, _ := filepath.EvalSymlinks(top)
	dirEval, _ := filepath.EvalSymlinks(dir)
	if filepath.Clean(topEval) != filepath.Clean(dirEval) {
		return g
	}
	g.IsRepo = true
	if s, ok := git(dir, "rev-list", "--count", "HEAD"); ok {
		g.CommitCount, _ = strconv.Atoi(s)
	}
	if s, ok := git(dir, "log", "-1", "--format=%ct"); ok {
		g.LastCommitUnix, _ = strconv.ParseInt(s, 10, 64)
	}
	if s, ok := git(dir, "rev-parse", "--abbrev-ref", "HEAD"); ok {
		g.Branch = s
	}
	if s, ok := git(dir, "status", "--porcelain"); ok && s != "" {
		g.Dirty = true
	}
	return g
}

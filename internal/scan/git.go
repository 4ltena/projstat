package scan

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// GitInfo holds git-derived signals for a project directory.
type GitInfo struct {
	IsRepo         bool
	CommitCount    int
	LastCommitUnix int64
	Branch         string
	Dirty          bool
}

// gitTimeout bounds every git invocation. A wedged repository must degrade one
// card, not stall the whole board.
const gitTimeout = 3 * time.Second

// commitCount caches rev-list --count by HEAD sha. Counting commits is the most
// expensive of the calls and the answer cannot change while HEAD does not.
var commitCount sync.Map // headSHA -> int

func git(dir string, args ...string) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	// GIT_OPTIONAL_LOCKS=0 keeps `status` from rewriting .git/index. Without it
	// we would race Claude Code for index.lock, and — because the server
	// fingerprints .git/index to decide what to re-scan — our own observation
	// would bump the mtime and drive an endless rescan loop.
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(out)), true
}

// ParseStatusV2 pulls the branch and the dirty flag out of
// `git status --porcelain=v2 --branch` output.
//
// Any line that is not a header means the tree is dirty. Untracked files ("?")
// count: that is what the previous `status --porcelain` did, and dropping it
// (by passing -uno) would quietly change how projects are classified.
func ParseStatusV2(out string) (branch string, dirty bool) {
	for _, line := range strings.Split(out, "\n") {
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "# branch.head ") {
			branch = strings.TrimSpace(strings.TrimPrefix(line, "# branch.head "))
			continue
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		dirty = true
	}
	return branch, dirty
}

// GitSignals collects git signals with at most two git processes. A missing repo
// returns IsRepo=false with all other fields zero; the caller treats those as
// missing, not failing.
func GitSignals(dir string) GitInfo {
	var g GitInfo

	// A project is only its own repo if .git sits directly in it. Checking with
	// Lstat costs nothing and skips both git processes for the majority of
	// directories that are not repositories at all.
	if _, err := os.Lstat(filepath.Join(dir, ".git")); err != nil {
		return g
	}
	g.IsRepo = true

	if s, ok := git(dir, "status", "--porcelain=v2", "--branch"); ok {
		g.Branch, g.Dirty = ParseStatusV2(s)
	}

	head := ""
	if s, ok := git(dir, "log", "-1", "--format=%H %ct"); ok {
		if sha, ts, found := strings.Cut(s, " "); found {
			head = sha
			g.LastCommitUnix, _ = strconv.ParseInt(strings.TrimSpace(ts), 10, 64)
		}
	}

	if head != "" {
		if n, ok := commitCount.Load(head); ok {
			g.CommitCount = n.(int)
		} else if s, ok := git(dir, "rev-list", "--count", "HEAD"); ok {
			n, _ := strconv.Atoi(s)
			commitCount.Store(head, n)
			g.CommitCount = n
		}
	}
	return g
}

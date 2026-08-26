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
	Ahead          int
	Behind         int
	HasUpstream    bool
	// DivergenceUnknown is true when an upstream is configured but its
	// remote-tracking ref is gone (routine after `fetch --prune` removes a
	// merged-and-deleted branch), so Ahead/Behind could not be read at all.
	// They stay zero in that case, but zero must not be mistaken for "in sync".
	DivergenceUnknown bool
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

// StatusV2 is what `git status --porcelain=v2 --branch` tells us in one call.
//
// Ahead/Behind/HasUpstream come from header lines the old implementation threw
// away. They cost no extra git process, which is what makes it worth reading
// them here rather than running `rev-list --count @{u}..HEAD` per project.
type StatusV2 struct {
	Branch      string
	Dirty       bool
	Ahead       int
	Behind      int
	HasUpstream bool
	// DivergenceUnknown is true when branch.upstream was present but
	// branch.ab never arrived — see ParseStatusV2.
	DivergenceUnknown bool
}

// ParseStatusV2 pulls the branch, the dirty flag and the upstream divergence
// out of `git status --porcelain=v2 --branch` output.
//
// Any line that is not a header means the tree is dirty. Untracked files ("?")
// count: that is what the previous `status --porcelain` did, and dropping it
// (by passing -uno) would quietly change how projects are classified.
//
// git omits both branch.upstream and branch.ab when no upstream is configured,
// so HasUpstream=false and Ahead=0 mean "never pushed", not "in sync". But git
// also omits branch.ab — while still emitting branch.upstream — when the
// upstream is configured yet its remote-tracking ref no longer exists (the
// routine case of `fetch --prune` removing a merged-and-deleted branch). That
// case must not read as "0 ahead, 0 behind" either: DivergenceUnknown flags it
// so callers can tell "in sync" from "we have no idea".
func ParseStatusV2(out string) StatusV2 {
	var s StatusV2
	sawAB := false
	for _, line := range strings.Split(out, "\n") {
		if line == "" {
			continue
		}
		switch {
		case strings.HasPrefix(line, "# branch.head "):
			s.Branch = strings.TrimSpace(strings.TrimPrefix(line, "# branch.head "))
		case strings.HasPrefix(line, "# branch.upstream "):
			s.HasUpstream = strings.TrimSpace(strings.TrimPrefix(line, "# branch.upstream ")) != ""
		case strings.HasPrefix(line, "# branch.ab "):
			s.Ahead, s.Behind = parseAheadBehind(strings.TrimPrefix(line, "# branch.ab "))
			sawAB = true
		case strings.HasPrefix(line, "#"):
			// other headers carry nothing we classify on
		default:
			s.Dirty = true
		}
	}
	s.DivergenceUnknown = s.HasUpstream && !sawAB
	return s
}

// parseAheadBehind reads the "+N -M" payload of a branch.ab header. A malformed
// payload yields zeros rather than an error: one unreadable repository must
// degrade a single card, never the whole board.
func parseAheadBehind(payload string) (ahead, behind int) {
	for _, f := range strings.Fields(payload) {
		if len(f) < 2 {
			continue
		}
		n, err := strconv.Atoi(f[1:])
		if err != nil {
			continue
		}
		switch f[0] {
		case '+':
			ahead = n
		case '-':
			behind = n
		}
	}
	return ahead, behind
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
		st := ParseStatusV2(s)
		g.Branch, g.Dirty = st.Branch, st.Dirty
		g.Ahead, g.Behind, g.HasUpstream = st.Ahead, st.Behind, st.HasUpstream
		g.DivergenceUnknown = st.DivergenceUnknown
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

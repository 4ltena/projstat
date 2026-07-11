package config

import (
	"path/filepath"
	"strings"
)

// ResolveProject maps a hook's cwd onto a configured project.
//
// It walks from cwd toward the root and takes the deepest project that contains
// it, so subdirectories, native worktrees (<project>/.claude/worktrees/<name>)
// and the superpowers fallback (<project>/.worktrees/<branch>) all resolve
// through one rule. Matching is done on path-segment boundaries via
// filepath.Rel: a prefix test would let "/projects/foo-bar" match "foo".
//
// git rev-parse --show-toplevel is deliberately not used: in a linked worktree
// it reports the worktree itself, and stale worktree entries from other
// machines exist in the wild.
func ResolveProject(cwd, root string, projects []Project) (Project, bool) {
	absCwd := evalClean(cwd)
	var best Project
	bestLen := -1
	for _, p := range projects {
		absProj := evalClean(filepath.Join(root, filepath.FromSlash(p.Path)))
		if !pathContains(absProj, absCwd) {
			continue
		}
		if len(absProj) > bestLen {
			best, bestLen = p, len(absProj)
		}
	}
	return best, bestLen >= 0
}

// pathContains reports whether child is dir itself or lies beneath it.
func pathContains(dir, child string) bool {
	rel, err := filepath.Rel(dir, child)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// evalClean resolves symlinks. A path that does not exist is still resolved
// through its deepest existing ancestor, with the missing remainder re-attached.
//
// Falling back to a purely lexical clean is not enough. A hook's cwd can name a
// directory that no longer exists, and a project can be configured before it is
// created; if one side of the comparison is resolved and the other is not, the
// two never match. On macOS this is the common case, not the corner case:
// /var is a symlink to /private/var, so an existing project resolves to
// /private/var/... while an unresolved cwd stays /var/... and containment fails.
func evalClean(p string) string {
	p = filepath.Clean(p)
	if e, err := filepath.EvalSymlinks(p); err == nil {
		return filepath.Clean(e)
	}
	dir, rest := p, ""
	for {
		parent := filepath.Dir(dir)
		if parent == dir {
			return p // reached the root without finding anything that exists
		}
		rest = filepath.Join(filepath.Base(dir), rest)
		dir = parent
		if e, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Clean(filepath.Join(e, rest))
		}
	}
}

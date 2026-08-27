package board

import (
	"github.com/4ltena/projstat/internal/config"
	"github.com/4ltena/projstat/internal/eventstore"
	"github.com/4ltena/projstat/internal/paths"
	"github.com/4ltena/projstat/internal/session"
)

// SessionsByProject reads the event log, derives every live session, and
// groups them by the project each one resolves to via config.ResolveProject
// — which walks worktrees and resolves symlinks so a session's cwd lands on
// the right project even from inside a native worktree, and checks
// path-segment boundaries so "foo" never matches "foobar".
//
// This was duplicated between health_cmd.go (package main) and
// internal/tui/app.go before this function folded them together:
// internal/tui cannot import package main, so the shared home is here, in
// internal/board, which both already import for the same reason — assembling
// what a state.Snapshot needs. See this package's own doc comment on Cache
// for the sibling half (project scanning) this now sits next to.
//
// Every failure here — no state home yet, no event log directory yet, an
// unreadable segment — yields an empty result rather than an error, so the
// caller's own board still renders; a health report or a live board with no
// event log yet is a legitimate, expected state, not a broken one.
//
// all is every derived session regardless of whether it resolved to a
// configured project — health_cmd.go's own "live sessions" count needs that
// total, distinct from byPath, which is grouped only from what did resolve.
func SessionsByProject(root string, projects []config.Project, now int64) (all []session.Session, byPath map[string][]session.Session) {
	byPath = map[string][]session.Session{}

	home, err := paths.StateHome()
	if err != nil {
		return nil, byPath
	}
	evs, _, err := eventstore.ReadAll(paths.EventsDir(home))
	if err != nil {
		return nil, byPath
	}

	all = session.Derive(evs, now)
	for _, s := range all {
		pc, ok := config.ResolveProject(s.CWD, root, projects)
		if !ok {
			continue
		}
		byPath[pc.Path] = append(byPath[pc.Path], s)
	}
	return all, byPath
}

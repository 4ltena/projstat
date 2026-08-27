package server

import (
	"context"
	"time"

	"github.com/4ltena/projstat/internal/board"
	"github.com/4ltena/projstat/internal/eventstore"
)

// Start runs the two loops: a cheap stat tick and a slow full sweep. It returns
// once ctx is done.
func (s *Server) Start(ctx context.Context) {
	s.cache.Refresh(s.cfg, s.root, time.Now().Unix(), true, board.SlowWorkers) // prime
	s.publish()

	// These periods are shared with the TUI's own local feed
	// (internal/tui/feed.go) via internal/board's own constants, so a board
	// scans on the same cadence whether it is served over HTTP or watched
	// directly from a terminal.
	fast := time.NewTicker(board.FastTick)
	slow := time.NewTicker(board.SlowTick)
	events := time.NewTicker(board.EventsTick)
	prune := time.NewTicker(time.Hour)
	// The reaper and the transcript index share the 5s tick: neither belongs on
	// the 1s tick, which exists to stat fingerprints and must stay cheap.
	reap := time.NewTicker(5 * time.Second)
	defer fast.Stop()
	defer slow.Stop()
	defer events.Stop()
	defer prune.Stop()
	defer reap.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-fast.C:
			if n := s.cache.Refresh(s.cfg, s.root, time.Now().Unix(), false, board.FastWorkers); n > 0 {
				s.publish()
			}
		case <-slow.C:
			if n := s.cache.Refresh(s.cfg, s.root, time.Now().Unix(), true, board.SlowWorkers); n > 0 {
				s.publish()
			}
		case <-events.C:
			if s.reloadSessions() {
				s.publish()
			}
		case <-prune.C:
			// main prunes once before serving. Without this the log would grow
			// without bound on a dashboard left running for weeks.
			if s.retention > 0 && s.eventsDir != "" {
				_, _ = eventstore.Prune(s.eventsDir, time.Now(), s.retention)
			}
		case now := <-reap.C:
			if s.index != nil {
				s.index.Refresh(s.root, s.cfg.Projects)
			}
			if s.terms != nil {
				s.terms.Reap(now)
			}
		}
	}
}

package board

import "time"

// Tick periods shared between the server's own background loop
// (internal/server/start.go) and the TUI's own local feed
// (internal/tui/feed.go), so a board scans on the same cadence whether it is
// served over HTTP or watched directly from a terminal — put here, in
// internal/board, specifically so both sides reference the one set of
// numbers rather than each hand-coding its own copy that could drift.
const (
	// FastTick is the cheap fingerprint-diff tick: Cache.Refresh only
	// recomputes a project whose Fingerprint actually moved, so this can run
	// often without approaching the ~25ms-per-project git cost Fingerprint's
	// own doc comment measures.
	FastTick = time.Second
	// FastWorkers bounds concurrent git invocations on the fast tick.
	FastWorkers = 4

	// SlowTick is the full-sweep tick: every configured project is
	// recomputed regardless of its fingerprint (force=true), the same
	// full-recompute a manual reload/Feed.Refresh also asks for.
	SlowTick = 30 * time.Second
	// SlowWorkers bounds concurrent git invocations on the slow tick and on
	// a forced refresh.
	SlowWorkers = 8

	// EventsTick is how often the event log is reread for live sessions —
	// numerically the same as FastTick today, kept as its own named
	// constant because it is a separate concern (session state, not project
	// fingerprints) that happens to share a period, the same two-ticker
	// shape internal/server/start.go's own fast/events tickers already use.
	EventsTick = time.Second
)

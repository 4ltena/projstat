package tui

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/4ltena/projstat/internal/annot"
	"github.com/4ltena/projstat/internal/board"
	"github.com/4ltena/projstat/internal/config"
	"github.com/4ltena/projstat/internal/model"
	"github.com/4ltena/projstat/internal/session"
	"github.com/4ltena/projstat/internal/tui/state"
)

// Feed supplies snapshots. There are two implementations because there are two
// situations: a projstat server is running, or it is not.
//
// When one is running, recomputing the same board in this process would double
// the git invocations for no gain, so the TUI subscribes instead (see
// NewSSEFeed). When none is, this process does the scanning itself, on the
// same tick periods internal/server/start.go uses (see NewLocalFeed and
// internal/board's own FastTick/SlowTick/EventsTick constants).
//
// Snapshots() never closes on its own while the feed is meant to keep
// running: a disconnect or a scan error degrades to "nothing new arrived",
// never to a closed channel a range loop would silently stop reading from.
// It does close once Close has been called and the producer has actually
// exited, so a caller's own `for snap := range feed.Snapshots()` terminates
// cleanly on shutdown instead of leaking.
type Feed interface {
	// Snapshots delivers the latest state.Snapshot as it becomes available.
	// The channel is buffered to exactly one slot and always coalesces: a
	// value nobody has read yet is replaced, never queued, because for a
	// snapshot the newest one is the only one that ever matters (see
	// sendLatest).
	Snapshots() <-chan state.Snapshot
	// Refresh asks the feed to recompute right now rather than waiting for
	// its own next tick — the palette's "reload board" action (see app.go's
	// reloadBoard). Fire-and-forget: the result, if anything changed,
	// arrives through Snapshots() like any other tick.
	Refresh()
	// Source names what is actually driving the board right now: "local" or
	// "server". Shown at the bottom-right of the status bar (see
	// withRightTag) because without it there is no way to tell "nothing
	// changed" apart from "nothing is watching" when the board sits still.
	Source() string
	// Close stops the feed's own background work. Safe to call more than
	// once.
	Close() error
}

// serverIsUp reports whether a projstat server answers on baseURL.
//
// It checks /api/meta specifically rather than the root: something else on
// the port would answer the root, and subscribing to it would hang the
// board.
func serverIsUp(baseURL string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/meta", nil)
	if err != nil {
		return false
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var meta map[string]any
	return json.NewDecoder(resp.Body).Decode(&meta) == nil
}

// ChooseFeed prefers a running server: it probes once, at startup, via
// serverIsUp, and subscribes if one answers. If none does, it scans locally
// instead — the server is never required (see this task's own report on why
// this package exists).
//
// A server found here is not assumed to stay up for the life of the process:
// newServerFeed's own fallback (see its doc comment) is what keeps the board
// moving if it later stops. ChooseFeed itself never polls a second time.
func ChooseFeed(root string, cfg config.Config, annots *annot.Store) (Feed, error) {
	baseURL := fmt.Sprintf("http://127.0.0.1:%d", cfg.Settings.Port)
	if serverIsUp(baseURL) {
		if f, err := newServerFeed(baseURL, root, cfg, annots); err == nil {
			return f, nil
		}
		// serverIsUp answered but the SSE subscription itself failed (torn
		// down between the two calls, a proxy answering /api/meta but not
		// /api/stream, ...) — fall through to scanning locally rather than
		// failing the whole board over a race this process cannot control.
	}
	return NewLocalFeed(root, cfg, annots)
}

// sendLatest pushes snap into ch, replacing whatever is already waiting
// there unread rather than blocking — the same coalescing rule
// internal/broadcast's own Hub.Publish uses for its SSE subscribers: for a
// state snapshot the newest value is the only one that ever matters, and a
// consumer that is momentarily busy (mid-frame, or paused behind a modal —
// see dashboard.applyFeedSnapshot) must never stall the goroutine producing
// them.
func sendLatest(ch chan state.Snapshot, snap state.Snapshot) {
	select {
	case ch <- snap:
		return
	default:
	}
	select {
	case <-ch:
	default:
	}
	select {
	case ch <- snap:
	default:
	}
}

// localFeed scans the configured projects itself, on the same tick periods
// internal/server/start.go uses (internal/board's own FastTick/SlowTick/
// EventsTick), via a private board.Cache — never the server's.
type localFeed struct {
	root   string
	cfg    config.Config
	annots *annot.Store
	cache  *board.Cache

	out       chan state.Snapshot
	refreshCh chan struct{}
	done      chan struct{}
	closeOnce sync.Once

	// lastSessionSig is read and written only from run's own goroutine —
	// never touched by any exported method — so it needs no lock of its own.
	lastSessionSig string
}

// NewLocalFeed primes its cache synchronously (the same "prime, then start
// ticking" order Server.Start uses) so the very first value Snapshots()
// offers is already real data, not an empty board that fills in a second
// later, then starts its own background tick loop.
func NewLocalFeed(root string, cfg config.Config, annots *annot.Store) (Feed, error) {
	f := &localFeed{
		root:      root,
		cfg:       cfg,
		annots:    annots,
		cache:     board.NewCache(),
		out:       make(chan state.Snapshot, 1),
		refreshCh: make(chan struct{}, 1),
		done:      make(chan struct{}),
	}

	now := time.Now().Unix()
	f.cache.Refresh(f.cfg, f.root, now, true, board.SlowWorkers)
	_, byPath := f.sessionsChanged(now) // establishes the baseline signature and this first grouping
	f.publish(byPath, now)

	go f.run()
	return f, nil
}

func (f *localFeed) Source() string                   { return "local" }
func (f *localFeed) Snapshots() <-chan state.Snapshot { return f.out }

// Refresh asks for an immediate forced full sweep rather than waiting for
// SlowTick. Dropped rather than queued if one is already pending — a second
// request before the first has even run asks for nothing a single one
// would not already do.
func (f *localFeed) Refresh() {
	select {
	case f.refreshCh <- struct{}{}:
	default:
	}
}

func (f *localFeed) Close() error {
	f.closeOnce.Do(func() { close(f.done) })
	return nil
}

func (f *localFeed) run() {
	defer close(f.out)

	fast := time.NewTicker(board.FastTick)
	slow := time.NewTicker(board.SlowTick)
	events := time.NewTicker(board.EventsTick)
	defer fast.Stop()
	defer slow.Stop()
	defer events.Stop()

	for {
		select {
		case <-f.done:
			return
		case <-f.refreshCh:
			now := time.Now().Unix()
			f.cache.Refresh(f.cfg, f.root, now, true, board.SlowWorkers)
			_, byPath := f.sessionsChanged(now)
			f.publish(byPath, now)
		case <-fast.C:
			now := time.Now().Unix()
			n := f.cache.Refresh(f.cfg, f.root, now, false, board.FastWorkers)
			changed, byPath := f.sessionsChanged(now)
			if n > 0 || changed {
				f.publish(byPath, now)
			}
		case <-slow.C:
			now := time.Now().Unix()
			n := f.cache.Refresh(f.cfg, f.root, now, true, board.SlowWorkers)
			changed, byPath := f.sessionsChanged(now)
			if n > 0 || changed {
				f.publish(byPath, now)
			}
		case <-events.C:
			now := time.Now().Unix()
			changed, byPath := f.sessionsChanged(now)
			if changed {
				f.publish(byPath, now)
			}
		}
	}
}

// sessionsChanged rereads the event log and reports whether the derived
// sessions actually differ from the last time this ran — the same
// "recompute cheaply, only publish on real change" rule
// Server.reloadSessions uses, so an idle machine does not keep nudging the
// UI goroutine every second forever. It also carries SetLive over to the
// cache the same way Server.reloadSessions does, keeping every
// model.Project's own Live flag accurate even though nothing in this
// package reads it today (see board.Cache.put's own doc comment on why that
// field is never left to drift).
func (f *localFeed) sessionsChanged(now int64) (bool, map[string][]session.Session) {
	all, byPath := board.SessionsByProject(f.root, f.cfg.Projects, now)
	sig := fmt.Sprintf("%v", all)
	changed := sig != f.lastSessionSig
	f.lastSessionSig = sig
	if changed {
		live := make(map[string]bool, len(byPath))
		for path := range byPath {
			live[path] = true
		}
		f.cache.SetLive(live)
	}
	return changed, byPath
}

// publish rebuilds a fresh state.Snapshot off the cache's current projects
// and the freshest sessions grouped by project, and sends it — see
// sendLatest's own doc comment on why this never blocks the tick loop.
func (f *localFeed) publish(byPath map[string][]session.Session, now int64) {
	snap := state.Build(f.cache.Snapshot(), byPath, nil, f.annots.All(), now)
	sendLatest(f.out, snap)
}

// sseSessionView mirrors internal/server's own sessionView JSON shape
// (internal/server/server.go) without importing internal/server, which pulls
// in the terminal manager, the HTTP handlers, and everything else a server
// needs and this package does not — nothing here needs anything from that
// type beyond the embedded session.Session and which project it resolved to.
type sseSessionView struct {
	session.Session
	Project string `json:"project"`
}

// ssePayload mirrors the object Server.snapshotJSON marshals: {"projects":
// [...model.Project], "sessions": [...sseSessionView], "unmappedDirs":
// [...string]}. unmappedDirs is not decoded here: it is a session cwd that
// resolved to no configured project, a different concept from state.Build's
// own "unregistered" (a project directory board.Build discovered but
// projects.toml does not list) — loadSnapshot never populated that parameter
// either (see its own former doc comment), so this keeps the same behavior
// rather than growing a new one this task was not asked for.
type ssePayload struct {
	Projects []model.Project  `json:"projects"`
	Sessions []sseSessionView `json:"sessions"`
}

// sseFirstEventTimeout bounds how long NewSSEFeed will wait for the server's
// own on-connect snapshot (handleStream always writes one immediately — see
// internal/server/server.go) before giving up and letting ChooseFeed fall
// back to scanning locally instead.
const sseFirstEventTimeout = 2 * time.Second

// sseFeed subscribes to a running projstat server's /api/stream. It is a
// pure subscriber: once its stream ends — the server stopped, the connection
// dropped, a frame failed to decode — it closes Snapshots() and returns,
// with no retry and no fallback of its own. newServerFeed is what layers
// "fall back to local and keep the board moving" on top of this, because
// only ChooseFeed's own caller has the root and config.Config a local scan
// would need; this type deliberately only takes what the brief's own
// interface promises (baseURL and the annotation store), which is not
// enough to build a localFeed itself.
type sseFeed struct {
	annots    *annot.Store
	out       chan state.Snapshot
	cancel    context.CancelFunc
	closeOnce sync.Once
}

// NewSSEFeed connects to baseURL's /api/stream and blocks until either the
// server's own on-connect snapshot arrives or sseFirstEventTimeout passes —
// so a caller never gets back a Feed whose Snapshots() might silently never
// produce anything. Everything after that first snapshot is delivered by a
// background goroutine.
func NewSSEFeed(baseURL string, annots *annot.Store) (Feed, error) {
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/stream", nil)
	if err != nil {
		cancel()
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		cancel()
		return nil, fmt.Errorf("sse: %s: unexpected status %s", baseURL, resp.Status)
	}

	f := &sseFeed{annots: annots, out: make(chan state.Snapshot, 1), cancel: cancel}
	br := bufio.NewReaderSize(resp.Body, 64*1024)

	type firstResult struct {
		snap state.Snapshot
		err  error
	}
	first := make(chan firstResult, 1)
	go func() {
		snap, err := f.nextEvent(br)
		first <- firstResult{snap, err}
	}()

	select {
	case r := <-first:
		if r.err != nil {
			resp.Body.Close()
			cancel()
			return nil, fmt.Errorf("sse: %s: %w", baseURL, r.err)
		}
		f.out <- r.snap
	case <-time.After(sseFirstEventTimeout):
		resp.Body.Close()
		cancel()
		return nil, fmt.Errorf("sse: %s: no snapshot within %s", baseURL, sseFirstEventTimeout)
	}

	go f.run(resp, br)
	return f, nil
}

func (f *sseFeed) Source() string                   { return "server" }
func (f *sseFeed) Snapshots() <-chan state.Snapshot { return f.out }

// Refresh is a no-op: there is no endpoint to make a running server rescan
// early, and it already ticks on its own schedule (internal/server/start.go)
// regardless of whether anything is subscribed. See newServerFeed's own
// Refresh, which forwards to whichever of this or a fallback localFeed is
// actually active — the local case is where a forced refresh can mean
// anything.
func (f *sseFeed) Refresh() {}

func (f *sseFeed) Close() error {
	f.closeOnce.Do(f.cancel)
	return nil
}

// run delivers every subsequent SSE event until the stream ends for any
// reason, then closes Snapshots() and returns.
func (f *sseFeed) run(resp *http.Response, br *bufio.Reader) {
	defer close(f.out)
	defer resp.Body.Close()
	for {
		snap, err := f.nextEvent(br)
		if err != nil {
			return
		}
		sendLatest(f.out, snap)
	}
}

// nextEvent reads lines until one full SSE event has accumulated and
// decodes it. A heartbeat (the server's own ":\n\n" comment, sent every 20s
// to keep the connection alive — see internal/server/server.go's
// handleStream) carries no "data:" line and is silently skipped rather than
// returned as an empty event.
func (f *sseFeed) nextEvent(br *bufio.Reader) (state.Snapshot, error) {
	var data []byte
	for {
		line, err := br.ReadString('\n')
		trimmed := strings.TrimRight(line, "\r\n")
		switch {
		case strings.HasPrefix(trimmed, "data:"):
			d := strings.TrimPrefix(trimmed, "data:")
			d = strings.TrimPrefix(d, " ")
			data = append(data, d...)
		case trimmed == "" && len(data) > 0:
			return f.decode(data)
		}
		if err != nil {
			return state.Snapshot{}, err
		}
	}
}

func (f *sseFeed) decode(data []byte) (state.Snapshot, error) {
	var payload ssePayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return state.Snapshot{}, err
	}
	byPath := map[string][]session.Session{}
	for _, sv := range payload.Sessions {
		byPath[sv.Project] = append(byPath[sv.Project], sv.Session)
	}
	return state.Build(payload.Projects, byPath, nil, f.annots.All(), time.Now().Unix()), nil
}

// serverFeed subscribes to a running server via sseFeed and, the moment that
// stream ends for any reason, falls back to scanning locally — "why this
// task exists" in this task's own brief: the server is never required, and a
// server that answered at startup is not guaranteed to still be there a
// minute later. Source() reports whichever of the two is actually driving
// the board right now, not just which ChooseFeed originally picked, so the
// bottom bar tells a viewer honestly why the board did or didn't just move.
type serverFeed struct {
	root   string
	cfg    config.Config
	annots *annot.Store

	out       chan state.Snapshot
	done      chan struct{}
	closeOnce sync.Once

	mu     sync.RWMutex
	source string
	active Feed
}

// newServerFeed builds the sseFeed itself (returning its error unchanged if
// even the first snapshot never arrives, so ChooseFeed can fall back to
// NewLocalFeed immediately rather than handing back a feed that starts
// already broken) and wraps it with the fallback behavior above.
func newServerFeed(baseURL, root string, cfg config.Config, annots *annot.Store) (Feed, error) {
	sf, err := NewSSEFeed(baseURL, annots)
	if err != nil {
		return nil, err
	}
	f := &serverFeed{
		root:   root,
		cfg:    cfg,
		annots: annots,
		out:    make(chan state.Snapshot, 1),
		done:   make(chan struct{}),
		source: "server",
		active: sf,
	}
	go f.pump(sf)
	return f, nil
}

func (f *serverFeed) Snapshots() <-chan state.Snapshot { return f.out }

func (f *serverFeed) Source() string {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.source
}

func (f *serverFeed) Refresh() {
	f.mu.RLock()
	active := f.active
	f.mu.RUnlock()
	if active != nil {
		active.Refresh()
	}
}

func (f *serverFeed) Close() error {
	f.closeOnce.Do(func() {
		close(f.done)
		f.mu.RLock()
		active := f.active
		f.mu.RUnlock()
		if active != nil {
			_ = active.Close()
		}
	})
	return nil
}

// pump relays whichever feed is currently active into f.out, and — the one
// thing a plain sseFeed cannot do for itself — swaps to a fresh localFeed
// the moment the active one's own Snapshots() channel closes, unless that
// closure was this feed's own Close() being called.
func (f *serverFeed) pump(current Feed) {
	for {
		ch := current.Snapshots()
	drain:
		for {
			select {
			case <-f.done:
				return
			case snap, ok := <-ch:
				if !ok {
					break drain
				}
				sendLatest(f.out, snap)
			}
		}

		select {
		case <-f.done:
			return
		default:
		}

		// NewLocalFeed does real git I/O (a full sweep) and can take
		// non-trivial wall time — Close() can run at any point during it.
		// The early f.done check above only rules out the case where Close()
		// had already happened before this started; it says nothing about
		// Close() happening while NewLocalFeed is in flight. publishLocal is
		// what closes that second window: it re-checks f.done under the same
		// lock it uses to publish lf, so "did Close() already run" and
		// "install lf as active" are decided atomically. Without that, a
		// Close() landing here would close the feed active at the time
		// (already-dead lf's predecessor) while this lf itself — fully
		// started, ticking — would still get published into f.active a
		// moment later and never be told to stop, leaking its goroutine for
		// the rest of the process's life.
		lf, err := NewLocalFeed(f.root, f.cfg, f.annots)
		if err != nil {
			// NewLocalFeed's own doc comment notes it has nothing in it that
			// can actually fail today; this is defensive, not reachable.
			return
		}
		if !f.publishLocal(lf) {
			return
		}
		current = lf
	}
}

// publishLocal installs lf as f's active feed unless f has already been
// closed, in which case it closes lf instead (so a localFeed built while
// Close() was in flight — see pump's own doc comment — never leaks its
// ticker goroutine) and reports false so pump knows to stop rather than
// loop on a feed nothing is ever meant to read from again.
func (f *serverFeed) publishLocal(lf Feed) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	select {
	case <-f.done:
		_ = lf.Close()
		return false
	default:
	}
	f.source = "local"
	f.active = lf
	return true
}

package tui

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/4ltena/projstat/internal/annot"
	"github.com/4ltena/projstat/internal/config"
	"github.com/4ltena/projstat/internal/model"
	"github.com/4ltena/projstat/internal/tui/state"
)

func TestChooseFeedPrefersARunningServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/meta" {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"version":"test"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	if !serverIsUp(srv.URL) {
		t.Error("a responding /api/meta must be detected")
	}
}

func TestChooseFeedFallsBackWhenNothingIsListening(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(http.NotFound))
	url := srv.URL
	srv.Close()

	if serverIsUp(url) {
		t.Error("a closed server must not be detected as up")
	}
}

func TestChooseFeedIgnoresANonProjstatServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("<html>not projstat</html>"))
	}))
	defer srv.Close()

	if serverIsUp(srv.URL) {
		t.Error("a server that does not answer /api/meta with JSON is not ours")
	}
}

// mustPort extracts the numeric port config.Settings.Port needs out of an
// httptest server's own URL ("http://127.0.0.1:PORT"), the shape ChooseFeed
// itself rebuilds via fmt.Sprintf("http://127.0.0.1:%d", ...).
func mustPort(t *testing.T, rawURL string) int {
	t.Helper()
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("url.Parse(%q): %v", rawURL, err)
	}
	_, portStr, err := net.SplitHostPort(u.Host)
	if err != nil {
		t.Fatalf("net.SplitHostPort(%q): %v", u.Host, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("strconv.Atoi(%q): %v", portStr, err)
	}
	return port
}

func mustAnnots(t *testing.T) *annot.Store {
	t.Helper()
	store, err := annot.Open(t.TempDir())
	if err != nil {
		t.Fatalf("annot.Open: %v", err)
	}
	return store
}

// recvSnapshot waits up to timeout for one value off ch, failing the test
// rather than hanging forever if none arrives — every Feed in this file is
// expected to deliver its first snapshot promptly (NewLocalFeed primes
// synchronously; NewSSEFeed blocks on its own sseFirstEventTimeout).
func recvSnapshotOrFail(t *testing.T, feed Feed, timeout time.Duration) {
	t.Helper()
	select {
	case _, ok := <-feed.Snapshots():
		if !ok {
			t.Fatal("Snapshots() closed before ever producing a value")
		}
	case <-time.After(timeout):
		t.Fatalf("no snapshot within %s", timeout)
	}
}

// TestChooseFeedFallsBackToLocalWhenNoServerIsListening drives ChooseFeed
// itself (not just serverIsUp) end to end: with nothing on the configured
// port, it must return a working local feed, not an error and not a feed
// that silently never produces anything.
func TestChooseFeedFallsBackToLocalWhenNoServerIsListening(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	port := mustPort(t, srv.URL)
	srv.Close()

	cfg := config.Config{Settings: config.Settings{Port: port}}
	feed, err := ChooseFeed(t.TempDir(), cfg, mustAnnots(t))
	if err != nil {
		t.Fatalf("ChooseFeed: %v", err)
	}
	defer feed.Close()

	if got := feed.Source(); got != "local" {
		t.Errorf("Source() = %q, want %q when nothing is listening", got, "local")
	}
	recvSnapshotOrFail(t, feed, time.Second)
}

// TestNewLocalFeedEmitsAnInitialSnapshotSynchronously proves NewLocalFeed
// primes before it ever returns: the very first value off Snapshots() must
// already be waiting, not arrive a tick period later.
func TestNewLocalFeedEmitsAnInitialSnapshotSynchronously(t *testing.T) {
	feed, err := NewLocalFeed(t.TempDir(), config.Config{}, mustAnnots(t))
	if err != nil {
		t.Fatalf("NewLocalFeed: %v", err)
	}
	defer feed.Close()

	if got := feed.Source(); got != "local" {
		t.Errorf("Source() = %q, want %q", got, "local")
	}

	select {
	case _, ok := <-feed.Snapshots():
		if !ok {
			t.Fatal("Snapshots() closed instead of offering the primed value")
		}
	default:
		t.Fatal("no snapshot was waiting immediately after NewLocalFeed returned")
	}
}

// TestLocalFeedRefreshProducesANewSnapshotWithoutWaitingForATick proves
// Refresh() is not merely accepted but actually forces an out-of-band
// publish — the mechanism reloadBoard (app.go) depends on.
func TestLocalFeedRefreshProducesANewSnapshotWithoutWaitingForATick(t *testing.T) {
	feed, err := NewLocalFeed(t.TempDir(), config.Config{}, mustAnnots(t))
	if err != nil {
		t.Fatalf("NewLocalFeed: %v", err)
	}
	defer feed.Close()

	recvSnapshotOrFail(t, feed, time.Second) // drain the primed value

	feed.Refresh()
	recvSnapshotOrFail(t, feed, time.Second)
}

// TestLocalFeedCloseStopsProducingAndClosesTheChannel proves Close is not
// merely idempotent-safe but actually shuts the producer down: pumpFeed's
// own `for snap := range feed.Snapshots()`-shaped loop (app.go) depends on
// this channel actually closing, not just going quiet.
func TestLocalFeedCloseStopsProducingAndClosesTheChannel(t *testing.T) {
	feed, err := NewLocalFeed(t.TempDir(), config.Config{}, mustAnnots(t))
	if err != nil {
		t.Fatalf("NewLocalFeed: %v", err)
	}
	recvSnapshotOrFail(t, feed, time.Second) // drain the primed value

	if err := feed.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := feed.Close(); err != nil {
		t.Fatalf("second Close must also be safe: %v", err)
	}

	select {
	case _, ok := <-feed.Snapshots():
		if ok {
			t.Error("Snapshots() produced a value after Close")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Snapshots() never closed after Close")
	}
}

// fakeStreamPayload builds the same JSON shape internal/server's own
// Server.snapshotJSON marshals ({"projects": [...model.Project],
// "sessions": [...], "unmappedDirs": [...]}), so sseFeed's own decode path
// is exercised against something structurally real rather than a
// hand-shaped fixture that could drift from the actual server.
func fakeStreamPayload(t *testing.T, path, name string) []byte {
	t.Helper()
	payload := map[string]any{
		"projects":     []model.Project{{Path: path, Name: name, Stage: model.StageCoding}},
		"sessions":     []any{},
		"unmappedDirs": []string{},
	}
	b, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal fake stream payload: %v", err)
	}
	return b
}

// TestChooseFeedSubscribesToARunningServerAndReceivesItsSnapshot spins up a
// minimal fake projstat server (real /api/meta, real /api/stream framing —
// "data: <json>\n\n") and proves ChooseFeed subscribes rather than scanning:
// Source() reports "server", and the first snapshot's rows come straight
// from what the fake server sent, not from a local scan of the (empty) temp
// root handed to ChooseFeed.
func TestChooseFeedSubscribesToARunningServerAndReceivesItsSnapshot(t *testing.T) {
	body := fakeStreamPayload(t, "tools/demo", "demo")

	mux := http.NewServeMux()
	mux.HandleFunc("/api/meta", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"version":"test"}`))
	})
	mux.HandleFunc("/api/stream", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: %s\n\n", body)
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		<-r.Context().Done() // keep the connection open like the real handler does
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	cfg := config.Config{Settings: config.Settings{Port: mustPort(t, srv.URL)}}
	feed, err := ChooseFeed(t.TempDir(), cfg, mustAnnots(t))
	if err != nil {
		t.Fatalf("ChooseFeed: %v", err)
	}
	defer feed.Close()

	if got := feed.Source(); got != "server" {
		t.Fatalf("Source() = %q, want %q with a live server answering", got, "server")
	}

	select {
	case snap, ok := <-feed.Snapshots():
		if !ok {
			t.Fatal("Snapshots() closed before ever producing a value")
		}
		if len(snap.Rows) != 1 || snap.Rows[0].Path != "tools/demo" {
			t.Fatalf("snapshot rows = %+v, want the one row the fake server sent", snap.Rows)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no snapshot arrived from the server feed")
	}
}

// TestServerFeedFallsBackToLocalWhenTheStreamEnds is item 2 of "why this
// task exists" in this task's own brief, proven end to end: a server found
// at startup is not guaranteed to still be there a minute later, and the
// board must not stop the moment it goes away. The fake server's /api/stream
// handler sends exactly one event and returns, ending the connection the
// same way a killed server or a dropped network path would.
func TestServerFeedFallsBackToLocalWhenTheStreamEnds(t *testing.T) {
	body := fakeStreamPayload(t, "tools/demo", "demo")

	mux := http.NewServeMux()
	mux.HandleFunc("/api/meta", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"version":"test"}`))
	})
	mux.HandleFunc("/api/stream", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: %s\n\n", body)
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		// Deliberately return without waiting on the request context: this
		// ends the response body the client is reading, the same as the
		// server process exiting mid-stream.
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	cfg := config.Config{Settings: config.Settings{Port: mustPort(t, srv.URL)}}
	feed, err := ChooseFeed(t.TempDir(), cfg, mustAnnots(t))
	if err != nil {
		t.Fatalf("ChooseFeed: %v", err)
	}
	defer feed.Close()

	if got := feed.Source(); got != "server" {
		t.Fatalf("Source() = %q, want %q before the stream ends", got, "server")
	}
	recvSnapshotOrFail(t, feed, 2*time.Second) // the one event the fake server sent

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if feed.Source() == "local" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := feed.Source(); got != "local" {
		t.Fatalf("Source() = %q, want %q once the server's stream ended — the board must fall back, not stop", got, "local")
	}

	// The board must not stop: a fallback localFeed with an empty temp root
	// still primed and published on its own construction, and that value
	// must reach this feed's own Snapshots() the same as any other tick.
	recvSnapshotOrFail(t, feed, 2*time.Second)
}

// TestPublishLocalClosesTheNewFeedWhenServerFeedWasClosedMeanwhile is a
// regression test for a lifecycle bug review found in pump: NewLocalFeed
// does real git I/O (a full sweep) and can take non-trivial wall time, and
// pump used to check f.done only before starting that call, not after. A
// Close() landing while NewLocalFeed was still running would close whatever
// was active at that moment, then pump would go on to publish the freshly
// built localFeed into f.active regardless — a feed nothing would ever read
// from again, its ticker goroutine leaking for the rest of the process's
// life.
//
// This is deliberately not a goroutine-timing test: reproducing the actual
// race would need the right interleaving between a live Close() call and a
// live NewLocalFeed call, which is exactly the kind of test that is flaky
// under CI and invisible to -race (this was never a data race — every read
// and write here was already lock-protected — it was a lifecycle/ordering
// bug). publishLocal is called directly and synchronously instead, with
// f.done already closed, so the outcome is fully deterministic: "Close()
// already happened" and "install lf as active" must be decided by the same
// lock acquisition, which this proves without any timing dependency at all.
func TestPublishLocalClosesTheNewFeedWhenServerFeedWasClosedMeanwhile(t *testing.T) {
	f := &serverFeed{out: make(chan state.Snapshot, 1), done: make(chan struct{})}
	close(f.done) // simulate Close() having already run while NewLocalFeed was in flight

	lf := newSpyFeed("local")
	if got := f.publishLocal(lf); got {
		t.Error("publishLocal returned true after f.done was already closed, want false")
	}
	if !lf.closed {
		t.Error("publishLocal did not close the localFeed built while f was being closed — this leaks its ticker goroutine")
	}
	if f.active == Feed(lf) {
		t.Error("publishLocal must not install a feed built after Close() as f's active feed")
	}
}

// TestPublishLocalInstallsTheNewFeedWhenNotClosed is publishLocal's other
// half: the ordinary case, where f is still live and the newly built local
// feed must actually take over — Source() flips to "local" and it is not
// closed.
func TestPublishLocalInstallsTheNewFeedWhenNotClosed(t *testing.T) {
	f := &serverFeed{out: make(chan state.Snapshot, 1), done: make(chan struct{})}

	lf := newSpyFeed("local")
	if got := f.publishLocal(lf); !got {
		t.Error("publishLocal returned false with f.done still open, want true")
	}
	if lf.closed {
		t.Error("publishLocal closed the feed it was supposed to install")
	}
	if f.active != Feed(lf) {
		t.Errorf("f.active = %v, want the published feed", f.active)
	}
	if f.source != "local" {
		t.Errorf("f.source = %q, want %q", f.source, "local")
	}
}

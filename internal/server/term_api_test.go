//go:build !windows

package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/4ltena/projstat/internal/config"
	"github.com/4ltena/projstat/internal/term"
)

const testToken = "0123456789abcdef0123456789abcdef"

func newTermServer(t *testing.T) (*httptest.Server, *term.Manager, string) {
	t.Helper()
	root := t.TempDir()
	// The shell is started with cwd set to the project directory, so it must
	// exist on disk; resolving the key to a path is not enough.
	if err := os.MkdirAll(filepath.Join(root, "p"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		Settings: config.Settings{Port: 7777},
		Projects: []config.Project{{Path: "p", Name: "p"}},
	}
	mgr := term.NewManager(term.Options{Max: 2, IdleTimeout: time.Hour, Scrollback: 4096})
	t.Cleanup(mgr.CloseAll)

	s := New(root, nil, cfg, Meta{}, Options{Terms: mgr, Token: testToken, Port: 7777})
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return ts, mgr, root
}

// httptest serves on a random port, so Host is 127.0.0.1:<random>; localOnly
// only looks at the hostname, and the Origin we send must match the configured
// port (7777), which is what the guard checks.
func post(t *testing.T, ts *httptest.Server, body string, tok, origin string) *http.Response {
	t.Helper()
	r, err := http.NewRequest("POST", ts.URL+"/api/term", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if tok != "" {
		r.Header.Set("Authorization", "Bearer "+tok)
	}
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	resp, err := ts.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestOpenTerminalRequiresTheToken(t *testing.T) {
	ts, _, _ := newTermServer(t)
	resp := post(t, ts, `{"project":"p","engine":"shell"}`, "", "http://127.0.0.1:7777")
	defer resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Errorf("status = %d, want 401", resp.StatusCode)
	}
}

func TestOpenTerminalRejectsAForeignOrigin(t *testing.T) {
	ts, _, _ := newTermServer(t)
	resp := post(t, ts, `{"project":"p","engine":"shell"}`, testToken, "http://evil.example.com")
	defer resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Errorf("status = %d, want 403 — a page on any site can reach 127.0.0.1", resp.StatusCode)
	}
}

func TestOpenTerminalRejectsAnUnknownProject(t *testing.T) {
	ts, _, _ := newTermServer(t)
	resp := post(t, ts, `{"project":"../../etc","engine":"shell"}`, testToken, "http://127.0.0.1:7777")
	defer resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Errorf("status = %d, want 404 — the directory comes from projects.toml, never from the body", resp.StatusCode)
	}
}

func TestOpenTerminalReportsCreationAndReuse(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "p"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{Projects: []config.Project{{Path: "p", Name: "p"}}}
	mgr := term.NewManager(term.Options{Max: 2, IdleTimeout: time.Hour, Scrollback: 4096})
	t.Cleanup(mgr.CloseAll)
	s := New(root, nil, cfg, Meta{}, Options{Terms: mgr})

	var firstID, firstLease, secondLease string
	for i, wantCreated := range []bool{true, false} {
		req := httptest.NewRequest(http.MethodPost, "/api/term", strings.NewReader(`{"project":"p","engine":"shell"}`))
		rr := httptest.NewRecorder()
		s.openTerm(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("call %d: status = %d, body = %s", i+1, rr.Code, rr.Body.String())
		}
		var opened struct {
			ID           string `json:"id"`
			Created      bool   `json:"created"`
			CleanupLease string `json:"cleanupLease"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &opened); err != nil {
			t.Fatal(err)
		}
		if opened.Created != wantCreated {
			t.Errorf("call %d: created = %v, want %v", i+1, opened.Created, wantCreated)
		}
		if i == 0 {
			firstID = opened.ID
			firstLease = opened.CleanupLease
			if firstLease == "" {
				t.Fatal("new terminal response has no cleanup lease")
			}
		} else if opened.ID != firstID {
			t.Errorf("call %d: id = %q, want reused %q", i+1, opened.ID, firstID)
		} else {
			secondLease = opened.CleanupLease
			if secondLease == "" || secondLease == firstLease {
				t.Errorf("reused terminal lease = %q, want an independent lease", secondLease)
			}
		}
	}

	// Each tab owns a lease. Releasing one stale response must retain the PTY
	// while another tab still has an outstanding response.
	req := httptest.NewRequest(http.MethodDelete,
		"/api/term/"+firstID+"?lease="+firstLease, nil)
	rr := httptest.NewRecorder()
	s.handleTerm(rr, req)
	if rr.Code != http.StatusAccepted {
		t.Fatalf("stale cleanup status = %d, want 202", rr.Code)
	}
	if _, ok := mgr.Get(firstID); !ok {
		t.Fatal("stale cleanup deleted a reused terminal")
	}

	// A WebSocket claim permanently revokes every outstanding cleanup lease.
	if _, ok := mgr.Claim(firstID); !ok {
		t.Fatal("could not claim reused terminal")
	}
	req = httptest.NewRequest(http.MethodDelete,
		"/api/term/"+firstID+"?lease="+secondLease, nil)
	rr = httptest.NewRecorder()
	s.handleTerm(rr, req)
	if rr.Code != http.StatusConflict {
		t.Fatalf("claimed cleanup status = %d, want 409", rr.Code)
	}
	if _, ok := mgr.Get(firstID); !ok {
		t.Fatal("cleanup deleted a WebSocket-claimed terminal")
	}
}

func TestTerminalRoundTrip(t *testing.T) {
	ts, _, root := newTermServer(t)
	_ = root

	resp := post(t, ts, `{"project":"p","engine":"shell"}`, testToken, "http://127.0.0.1:7777")
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("open: status = %d", resp.StatusCode)
	}
	var opened struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&opened); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	url := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/term/" + opened.ID + "/ws?t=" + testToken
	c, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{"http://127.0.0.1:7777"}},
	})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.CloseNow()

	// 不正な UTF-8 を含むバイト列を往復させる。base64 でなければここで壊れる。
	send := map[string]string{"t": "in", "d": base64.StdEncoding.EncodeToString([]byte("printf 'MARK\\xff\\xfeOK\\n'\n"))}
	b, _ := json.Marshal(send)
	if err := c.Write(ctx, websocket.MessageText, b); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(8 * time.Second)
	var acc []byte
	for time.Now().Before(deadline) {
		_, msg, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		var f struct {
			T string `json:"t"`
			D string `json:"d"`
		}
		if json.Unmarshal(msg, &f) != nil || f.T != "out" {
			continue
		}
		d, err := base64.StdEncoding.DecodeString(f.D)
		if err != nil {
			t.Fatalf("frame payload is not base64: %v", err)
		}
		acc = append(acc, d...)
		if strings.Contains(string(acc), "MARK\xff\xfeOK") {
			return
		}
	}
	t.Fatalf("never saw the round-tripped bytes; got %q", acc)
}

// An abruptly dropped client — a crashed tab, a lost network — must free the
// PTY's subscription. A held subscription pins the terminal against the idle
// reaper (idleSince returns 0 while a subscriber is attached), so a leak here is
// permanent and repeats exhaust the terminal limit — a self-inflicted denial of
// service.
//
// This asserts the invariant (disconnect frees the subscription); it does not
// prove the readGone mechanism in isolation. Under httptest the hijacked
// connection's context happens to be cancelled on the peer's close, so this
// passes even without readGone — the leak was reproduced only against a real
// server, with a goroutine dump, during review. readGone is the fix for that
// real case; this test guards the end-state and would catch a regression that
// dropped the subscription cleanup entirely.
func TestBridgeFreesTheSubscriptionOnAbruptDisconnect(t *testing.T) {
	ts, mgr, _ := newTermServer(t)

	resp := post(t, ts, `{"project":"p","engine":"shell"}`, testToken, "http://127.0.0.1:7777")
	var opened struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&opened); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	url := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/term/" + opened.ID + "/ws?t=" + testToken
	c, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{"http://127.0.0.1:7777"}},
	})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	// Let the bridge subscribe and flush the backlog.
	attached := func() int {
		for _, info := range mgr.List() {
			if info.ID == opened.ID {
				return info.Attached
			}
		}
		return -1
	}
	deadline := time.Now().Add(3 * time.Second)
	for attached() < 1 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if attached() != 1 {
		t.Fatalf("terminal never showed an attached subscriber (got %d)", attached())
	}

	// Hard close: no graceful WebSocket handshake, just drop it — a crashed tab.
	c.CloseNow()

	deadline = time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if attached() == 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("subscription still held %d after the client dropped: the bridge goroutine leaked", attached())
}

func TestWSRejectsAForeignOrigin(t *testing.T) {
	ts, _, _ := newTermServer(t)
	resp := post(t, ts, `{"project":"p","engine":"shell"}`, testToken, "http://127.0.0.1:7777")
	var opened struct {
		ID string `json:"id"`
	}
	json.NewDecoder(resp.Body).Decode(&opened)
	resp.Body.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	url := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/term/" + opened.ID + "/ws?t=" + testToken
	_, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{"http://evil.example.com"}},
	})
	if err == nil {
		t.Fatal("a WebSocket from a foreign origin was accepted: this is the whole threat model")
	}
}

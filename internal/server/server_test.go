package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/4ltena/projstat/internal/config"
	"github.com/4ltena/projstat/internal/event"
	"github.com/4ltena/projstat/internal/eventstore"
	"github.com/4ltena/projstat/internal/model"
	"github.com/4ltena/projstat/internal/session"
	"github.com/4ltena/projstat/internal/term"
)

func mkfile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// newTestServer builds a server over a temp root with one project "A" and an
// empty event log. SettingsPath points into a temp dir: a test must never read
// or write the real ~/.claude/settings.json.
func newTestServer(t *testing.T) *Server {
	t.Helper()
	root := t.TempDir()
	mkfile(t, filepath.Join(root, "projects.toml"),
		"[settings]\nport = 7777\n\n[[project]]\npath = \"A\"\nname = \"A\"\n")
	mkfile(t, filepath.Join(root, "A", "README.md"), "# a")

	cfg, err := config.Load(filepath.Join(root, "projects.toml"), root)
	if err != nil {
		t.Fatal(err)
	}
	events := filepath.Join(t.TempDir(), "events")
	if err := os.MkdirAll(events, 0o700); err != nil {
		t.Fatal(err)
	}
	srv := New(root, fstest.MapFS{"index.html": {Data: []byte("<html>ok</html>")}}, cfg,
		Meta{Version: "test"},
		Options{
			EventsDir:    events,
			Retention:    30,
			SettingsPath: filepath.Join(t.TempDir(), "settings.json"),
		})
	// Handlers read the cache and never scan; Start would prime it. Drive the
	// same refresh directly instead of racing a ticker.
	srv.cache.Refresh(cfg, root, time.Now().Unix(), true, 1)
	return srv
}

func TestAPIProjects(t *testing.T) {
	root := t.TempDir()
	mkfile(t, filepath.Join(root, "A", "docs/superpowers/specs/2026-06-01-a-design.md"), "# a")
	mkfile(t, filepath.Join(root, "projects.toml"),
		"[settings]\nport = 7777\n\n[[project]]\npath = \"A\"\nname = \"A\"\n")

	static := fstest.MapFS{"index.html": {Data: []byte("<html>ok</html>")}}
	cfg, err := config.Load(filepath.Join(root, "projects.toml"), root)
	if err != nil {
		t.Fatal(err)
	}
	srv := New(root, static, cfg, Meta{Version: "test"}, Options{})
	// The handler reads the cache and never scans. Start would prime it; this
	// test drives the same refresh directly instead of racing a ticker.
	srv.cache.Refresh(cfg, root, time.Now().Unix(), true, 1)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/projects")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	var got []model.Project
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "A" || got[0].Stage != model.StagePlanning {
		t.Fatalf("unexpected: %+v", got)
	}

	// index.html served at /
	r2, err2 := http.Get(ts.URL + "/")
	if err2 != nil {
		t.Fatal(err2)
	}
	defer r2.Body.Close()
	if r2.StatusCode != 200 {
		t.Fatalf("index status %d", r2.StatusCode)
	}
}

func TestAPIProjectsIncludesInstructionDefinedProject(t *testing.T) {
	root := t.TempDir()
	mkfile(t, filepath.Join(root, "group", "marker-only", "AGENTS.md"), "# marker only")

	cfg, err := config.Load(filepath.Join(root, "projects.toml"), root)
	if err != nil {
		t.Fatal(err)
	}
	srv := New(root, fstest.MapFS{}, cfg, Meta{Version: "test"}, Options{})
	srv.cache.Refresh(cfg, root, time.Now().Unix(), true, 1)
	req := httptest.NewRequest(http.MethodGet, "/api/projects", nil)
	req.Host = "127.0.0.1:7777"
	rr := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("code = %d, body = %s", rr.Code, rr.Body.String())
	}

	var got []model.Project
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Path != "group/marker-only" || got[0].Name != "marker-only" || got[0].Category != "group" {
		t.Fatalf("projects = %+v", got)
	}
}

func TestProjectPayloadsOmitRemovedClassificationFields(t *testing.T) {
	srv := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/api/projects", nil)
	req.Host = "127.0.0.1:7777"
	rr := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("code = %d", rr.Code)
	}

	for name, payload := range map[string][]byte{
		"api":          rr.Body.Bytes(),
		"sse snapshot": srv.snapshotJSON(),
	} {
		if bytes.Contains(payload, []byte(`"confidence"`)) || bytes.Contains(payload, []byte(`"hasClaudeMd"`)) {
			t.Errorf("%s contains a removed classification field: %s", name, payload)
		}
	}
}

func TestAPIMeta(t *testing.T) {
	root := t.TempDir()
	mkfile(t, filepath.Join(root, "projects.toml"), "[settings]\nport = 7777\n")
	cfg, err := config.Load(filepath.Join(root, "projects.toml"), root)
	if err != nil {
		t.Fatal(err)
	}
	srv := New(root, fstest.MapFS{}, cfg, Meta{Version: "1.2.3", Commit: "abc1234", Date: "2026-06-25"}, Options{})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/meta")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var m Meta
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		t.Fatal(err)
	}
	if m.Version != "1.2.3" || m.Commit != "abc1234" || m.Date != "2026-06-25" {
		t.Fatalf("unexpected meta: %+v", m)
	}
}

func TestAPIMetaReportsTerminalAvailability(t *testing.T) {
	cfg := config.Config{Settings: config.Settings{Port: 7777}}
	mgr := term.NewManager(term.Options{})

	for _, tt := range []struct {
		name string
		opts Options
		want bool
	}{
		{name: "disabled", opts: Options{}, want: false},
		{name: "configured", opts: Options{Terms: mgr, Token: "token", Port: 7777}, want: mgr.Supported()},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := New(t.TempDir(), fstest.MapFS{}, cfg, Meta{}, tt.opts)
			req := httptest.NewRequest(http.MethodGet, "/api/meta", nil)
			req.Host = "127.0.0.1:7777"
			rr := httptest.NewRecorder()
			srv.Handler().ServeHTTP(rr, req)

			var got metaView
			if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got.TerminalEnabled != tt.want {
				t.Fatalf("terminalEnabled = %v, want %v", got.TerminalEnabled, tt.want)
			}
			if got.Platform != runtime.GOOS {
				t.Fatalf("platform = %q, want %q", got.Platform, runtime.GOOS)
			}
		})
	}
}

func TestHostHeaderIsValidated(t *testing.T) {
	srv := newTestServer(t)
	h := srv.Handler()

	for _, host := range []string{"evil.example.com", "attacker.local:7777"} {
		req := httptest.NewRequest("GET", "/api/projects", nil)
		req.Host = host
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusForbidden {
			t.Fatalf("Host %q got %d, want 403 (DNS rebinding must be blocked)", host, rr.Code)
		}
	}
	for _, host := range []string{"127.0.0.1:7777", "localhost:7777"} {
		req := httptest.NewRequest("GET", "/api/projects", nil)
		req.Host = host
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("Host %q got %d, want 200", host, rr.Code)
		}
	}
}

func TestStreamSendsAnImmediateSnapshot(t *testing.T) {
	srv := newTestServer(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	req, _ := http.NewRequest("GET", ts.URL+"/api/stream", nil)
	req.Host = "127.0.0.1:7777"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("Content-Type = %q", ct)
	}

	// EventSource は自動再接続する。接続直後にスナップショットを送らないと、
	// 再接続のたびに UI が古いまま固まる。
	buf := make([]byte, 4096)
	done := make(chan int, 1)
	go func() {
		n, _ := resp.Body.Read(buf)
		done <- n
	}()
	select {
	case n := <-done:
		if n == 0 || !bytes.Contains(buf[:n], []byte("data:")) {
			t.Fatalf("no snapshot on connect: %q", buf[:n])
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the stream sent nothing on connect")
	}
}

func TestSessionsEndpointReturnsJSON(t *testing.T) {
	srv := newTestServer(t)
	req := httptest.NewRequest("GET", "/api/sessions", nil)
	req.Host = "127.0.0.1:7777"
	rr := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("code = %d", rr.Code)
	}
	var got []any
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
		t.Fatalf("not a JSON array: %v (%s)", err, rr.Body.String())
	}
}

// An empty log must serialize as [] and not null: the UI reads .length off it.
func TestSessionsEndpointIsAnArrayWhenTheLogIsEmpty(t *testing.T) {
	srv := newTestServer(t)
	req := httptest.NewRequest("GET", "/api/sessions", nil)
	req.Host = "127.0.0.1:7777"
	rr := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)
	if body := strings.TrimSpace(rr.Body.String()); body != "[]" {
		t.Fatalf("body = %s, want []", body)
	}
}

// The whole point of the task: events on disk become sessions on the board,
// mapped onto a configured project, and an unchanged log does not push a frame.
func TestHandoffAndTranscriptsRejectUnknownProjects(t *testing.T) {
	root := t.TempDir()
	cfg := config.Config{
		Settings: config.Settings{Port: 7777},
		Projects: []config.Project{{Path: "p", Name: "p"}},
	}
	s := New(root, nil, cfg, Meta{}, Options{})
	h := s.Handler()

	for _, path := range []string{"/api/handoff?project=../etc", "/api/transcripts?project=nope"} {
		r := httptest.NewRequest("GET", path, nil)
		r.Host = "127.0.0.1:7777"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusNotFound {
			t.Errorf("%s: code = %d, want 404", path, w.Code)
		}
	}
}

func TestReloadSessionsMapsEventsOntoProjects(t *testing.T) {
	srv := newTestServer(t)
	now := time.Now().Unix()
	cwd := filepath.Join(srv.root, "A", "sub", "dir")

	for _, e := range []event.Event{
		{V: event.SchemaVersion, Ev: event.EvSessionStart, TS: now - 20, SID: "s1", CWD: cwd, Src: "startup"},
		{V: event.SchemaVersion, Ev: event.EvUserPromptSubmit, TS: now - 10, SID: "s1", CWD: cwd},
		{V: event.SchemaVersion, Ev: event.EvNotification, TS: now - 5, SID: "s1", CWD: cwd, MType: "permission"},
	} {
		if err := eventstore.Append(srv.eventsDir, e); err != nil {
			t.Fatal(err)
		}
	}

	if !srv.reloadSessions() {
		t.Fatal("reloadSessions = false after writing events; the board would never update")
	}
	if srv.reloadSessions() {
		t.Fatal("reloadSessions = true on an unchanged log; an idle machine would push SSE frames forever")
	}

	req := httptest.NewRequest("GET", "/api/sessions", nil)
	req.Host = "127.0.0.1:7777"
	rr := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rr, req)

	var got []sessionView
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d sessions, want 1: %s", len(got), rr.Body.String())
	}
	if got[0].SID != "s1" || got[0].Status != session.Blocked || got[0].BlockedOn != "permission" {
		t.Fatalf("unexpected session: %+v", got[0])
	}
	if got[0].Project != "A" || got[0].Name != "A" {
		t.Fatalf("cwd %q did not resolve onto project A: %+v", cwd, got[0])
	}

	// The event layer decorates Live and touches neither stage field owned by the
	// scan layer.
	for _, p := range srv.cache.Snapshot() {
		if p.Path == "A" && !p.Live {
			t.Fatal("project A has an open session but Live = false")
		}
	}
}

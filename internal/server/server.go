package server

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/4ltena/projstat/internal/board"
	"github.com/4ltena/projstat/internal/broadcast"
	"github.com/4ltena/projstat/internal/config"
	"github.com/4ltena/projstat/internal/eventstore"
	"github.com/4ltena/projstat/internal/handoff"
	"github.com/4ltena/projstat/internal/hooksetup"
	"github.com/4ltena/projstat/internal/model"
	"github.com/4ltena/projstat/internal/session"
	"github.com/4ltena/projstat/internal/term"
	"github.com/4ltena/projstat/internal/transcript"
)

// Meta is the build/version info served at /api/meta.
type Meta struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Date    string `json:"date"`
}

// metaView is Meta plus the health of the event layer: how many log lines did
// not parse, how many session cwds fell outside every configured project, and
// whether the hook is installed at all. An empty board is ambiguous without
// them — nothing running, or nothing wired up?
type metaView struct {
	Meta
	Corrupt         int    `json:"corrupt"`
	Unmapped        int    `json:"unmapped"`
	HooksInstalled  int    `json:"hooksInstalled"`
	TerminalEnabled bool   `json:"terminalEnabled"`
	Platform        string `json:"platform"`
}

// Options carries the machine-local state the server reads. The server never
// writes any of it: the hook owns the event log, and settings.json belongs to
// `projstat hooks install`.
type Options struct {
	EventsDir    string // JSONL segments written by the hook
	Retention    int    // days of event log to keep
	SettingsPath string // ~/.claude/settings.json, read only, to report hook status

	// Terms is nil when the terminal layer is disabled (-no-terminal, config,
	// or an unsupported platform). A nil manager makes every /api/term route
	// 404: the feature is not merely hidden in the UI, it is absent.
	Terms *term.Manager
	Token string // required by the /api/term routes; empty disables them
	Port  int    // the configured port, used for the Origin check

	// Index is the in-memory transcript index. Nil disables /api/transcripts
	// (it still 200s with an empty array) and the 5s index refresh.
	Index *transcript.Index
}

type Server struct {
	root      string
	staticFS  fs.FS
	cfg       config.Config
	meta      Meta
	cache     *board.Cache
	hub       *broadcast.Hub
	eventsDir string
	retention int
	settings  string
	terms     *term.Manager
	token     string
	port      int
	index     *transcript.Index

	mu sync.RWMutex
	// sessions is what the board shows. unmappedDirs holds the cwds that landed
	// in no configured project and were therefore dropped: without surfacing
	// them, a session in a project that is missing from projects.toml simply
	// vanishes from the board with no explanation. projects.toml is only
	// generated when absent, so any directory created after the first run is
	// invisible until the user adds it — which is exactly the case that bites.
	sessions     []sessionView
	unmappedDirs []string
	corrupt      int
	unmapped     int
	lastSig      string
}

// maxUnmappedShown bounds the cwd list we keep for the UI. It is a hint, not a
// log: a handful is enough to tell the user which project to add.
const maxUnmappedShown = 5

// sessionView is a derived session plus the project it landed in. session.Session
// is embedded, so the JSON stays flat.
type sessionView struct {
	session.Session
	Project  string `json:"project"`
	Name     string `json:"name"`
	Category string `json:"category"`
}

// New builds a Server rooted at root, serving staticFS for non-API routes.
// cfg is loaded once by the caller at startup; the server does not re-read or
// regenerate projects.toml per request.
func New(root string, staticFS fs.FS, cfg config.Config, meta Meta, opts Options) *Server {
	return &Server{
		root:      root,
		staticFS:  staticFS,
		cfg:       cfg,
		meta:      meta,
		cache:     board.NewCache(),
		hub:       broadcast.New(),
		eventsDir: opts.EventsDir,
		retention: opts.Retention,
		settings:  opts.SettingsPath,
		terms:     opts.Terms,
		token:     opts.Token,
		port:      opts.Port,
		index:     opts.Index,
		sessions:  []sessionView{},
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/projects", s.handleProjects)
	mux.HandleFunc("/api/sessions", s.handleSessions)
	mux.HandleFunc("/api/stream", s.handleStream)
	mux.HandleFunc("/api/meta", s.handleMeta)
	mux.HandleFunc("/api/transcripts", s.handleTranscripts)
	mux.HandleFunc("/api/handoff", s.handleHandoff)
	if s.termsEnabled() {
		term := http.HandlerFunc(s.handleTerm)
		mux.Handle("/api/term", guardTerm(s.token, s.port, term))
		mux.Handle("/api/term/", guardTerm(s.token, s.port, term))
	}
	mux.Handle("/", http.FileServer(http.FS(s.staticFS)))
	return localOnly(mux)
}

func (s *Server) termsEnabled() bool {
	return s.terms != nil && s.token != "" && s.terms.Supported()
}

// localOnly rejects requests whose Host is not loopback. projstat binds to
// 127.0.0.1, but without this a page on any website could point a DNS name at
// 127.0.0.1 and read the user's project list from the browser.
func localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		switch host {
		case "127.0.0.1", "localhost", "::1", "[::1]":
			next.ServeHTTP(w, r)
		default:
			http.Error(w, "forbidden", http.StatusForbidden)
		}
	})
}

// Snapshot returns the cached projects. Request paths read the cache and never
// shell out to git: the tick owns recomputation.
func (s *Server) Snapshot() []model.Project {
	return s.cache.Snapshot()
}

func (s *Server) handleProjects(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(s.cache.Snapshot())
}

func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(s.sessionsSnapshot())
}

// projectDir resolves a project key from projects.toml to its absolute path.
// The key is the only thing the browser may name.
func (s *Server) projectDir(key string) (string, bool) {
	for _, p := range s.cfg.Projects {
		if p.Path == key {
			return filepath.Join(s.root, filepath.FromSlash(p.Path)), true
		}
	}
	return "", false
}

func (s *Server) handleTranscripts(w http.ResponseWriter, r *http.Request) {
	key := r.URL.Query().Get("project")
	if _, ok := s.projectDir(key); !ok {
		http.Error(w, "no such project", http.StatusNotFound)
		return
	}
	out := []transcript.Session{}
	if s.index != nil {
		byProject := s.index.ByProject(s.root, s.cfg.Projects)
		out = byProject[key]
		if out == nil {
			out = []transcript.Session{}
		}
		if !s.cfg.Settings.Transcripts.Titles {
			// The title is conversation content. When the user turns it off, the
			// board still lists the sessions — it just stops quoting them.
			redacted := make([]transcript.Session, len(out))
			copy(redacted, out)
			for i := range redacted {
				redacted[i].Title = ""
			}
			out = redacted
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(out)
}

func (s *Server) handleHandoff(w http.ResponseWriter, r *http.Request) {
	dir, ok := s.projectDir(r.URL.Query().Get("project"))
	if !ok {
		http.Error(w, "no such project", http.StatusNotFound)
		return
	}
	text, path, found := handoff.Read(dir)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(map[string]any{"found": found, "path": path, "text": text})
}

func (s *Server) handleMeta(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	corrupt, unmapped := s.corrupt, s.unmapped
	s.mu.RUnlock()

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(metaView{
		Meta:            s.meta,
		Corrupt:         corrupt,
		Unmapped:        unmapped,
		HooksInstalled:  s.hooksInstalled(),
		TerminalEnabled: s.termsEnabled(),
		Platform:        runtime.GOOS,
	})
}

// hooksInstalled counts our entries in settings.json. Read-only: installing and
// uninstalling are the user's to run.
func (s *Server) hooksInstalled() int {
	if s.settings == "" {
		return 0
	}
	b, err := os.ReadFile(s.settings)
	if err != nil {
		return 0
	}
	return hooksetup.Installed(b)
}

// sessionsSnapshot returns the derived sessions, never nil: the UI reads
// .length off the array and a JSON null would break the board.
func (s *Server) sessionsSnapshot() []sessionView {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.sessions == nil {
		return []sessionView{}
	}
	return s.sessions
}

// reloadSessions re-reads the event log and folds it. It reports whether the
// derived state actually changed, so an idle machine does not push SSE frames.
func (s *Server) reloadSessions() bool {
	evs, corrupt, err := eventstore.ReadAll(s.eventsDir)
	if err != nil {
		return false
	}
	derived := session.Derive(evs, time.Now().Unix())

	views := make([]sessionView, 0, len(derived))
	live := map[string]bool{}
	unmapped := 0
	seen := map[string]bool{}
	dirs := []string{}
	for _, d := range derived {
		pc, ok := config.ResolveProject(d.CWD, s.root, s.cfg.Projects)
		if !ok {
			unmapped++
			if !seen[d.CWD] && len(dirs) < maxUnmappedShown {
				seen[d.CWD] = true
				dirs = append(dirs, d.CWD)
			}
			continue
		}
		name := pc.Name
		if name == "" {
			name = filepath.Base(pc.Path)
		}
		views = append(views, sessionView{Session: d, Project: pc.Path, Name: name, Category: pc.Category})
		live[pc.Path] = true
	}

	sig := fmt.Sprintf("%v|%d|%d|%v", views, corrupt, unmapped, dirs)
	s.mu.Lock()
	changed := sig != s.lastSig
	s.sessions, s.corrupt, s.unmapped, s.unmappedDirs, s.lastSig = views, corrupt, unmapped, dirs, sig
	s.mu.Unlock()
	if changed {
		s.cache.SetLive(live)
	}
	return changed
}

func (s *Server) snapshotJSON() []byte {
	s.mu.RLock()
	dirs := s.unmappedDirs
	s.mu.RUnlock()
	if dirs == nil {
		dirs = []string{}
	}
	b, _ := json.Marshal(map[string]any{
		"projects":     s.cache.Snapshot(),
		"sessions":     s.sessionsSnapshot(),
		"unmappedDirs": dirs,
	})
	return b
}

func (s *Server) publish() { s.hub.Publish(s.snapshotJSON()) }

func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch, cancel := s.hub.Subscribe()
	defer cancel()

	rc := http.NewResponseController(w)
	write := func(b []byte) bool {
		if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
			return false
		}
		return rc.Flush() == nil
	}

	// EventSource reconnects on its own. Without a snapshot on connect, every
	// reconnect would leave the UI frozen on stale data until something moves.
	if !write(s.snapshotJSON()) {
		return
	}

	beat := time.NewTicker(20 * time.Second)
	defer beat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case b, ok := <-ch:
			if !ok || !write(b) {
				return
			}
		case <-beat.C:
			if _, err := fmt.Fprint(w, ":\n\n"); err != nil {
				return
			}
			if rc.Flush() != nil {
				return
			}
		}
	}
}

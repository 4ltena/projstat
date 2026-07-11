package server

import (
	"encoding/json"
	"io/fs"
	"net/http"

	"github.com/4ltena/projstat/internal/config"
	"github.com/4ltena/projstat/internal/model"
)

// Meta is the build/version info served at /api/meta.
type Meta struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Date    string `json:"date"`
}

type Server struct {
	root     string
	staticFS fs.FS
	cfg      config.Config
	meta     Meta
	cache    *cache
}

// New builds a Server rooted at root, serving staticFS for non-API routes.
// cfg is loaded once by the caller at startup; the server does not re-read or
// regenerate projects.toml per request.
func New(root string, staticFS fs.FS, cfg config.Config, meta Meta) *Server {
	return &Server{root: root, staticFS: staticFS, cfg: cfg, meta: meta, cache: newCache()}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/projects", s.handleProjects)
	mux.HandleFunc("/api/meta", s.handleMeta)
	mux.Handle("/", http.FileServer(http.FS(s.staticFS)))
	return mux
}

// Snapshot returns the cached projects. Request paths read the cache and never
// shell out to git: the tick owns recomputation.
func (s *Server) Snapshot() []model.Project {
	return s.cache.snapshot()
}

func (s *Server) handleProjects(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(s.cache.snapshot())
}

func (s *Server) handleMeta(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(s.meta)
}

// publish notifies SSE subscribers that the snapshot moved. Task 13 wires the
// broadcast hub; until then a refresh simply has no one to tell.
func (s *Server) publish() {}

// reloadSessions re-reads the event log and reports whether anything changed.
// Task 13 wires the event layer; until then there is nothing to reload.
func (s *Server) reloadSessions() bool { return false }

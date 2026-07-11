package server

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"path/filepath"
	"time"

	"github.com/4ltena/projstat/internal/config"
	"github.com/4ltena/projstat/internal/enrich"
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
}

// New builds a Server rooted at root, serving staticFS for non-API routes.
// cfg is loaded once by the caller at startup; the server does not re-read or
// regenerate projects.toml per request.
func New(root string, staticFS fs.FS, cfg config.Config, meta Meta) *Server {
	return &Server{root: root, staticFS: staticFS, cfg: cfg, meta: meta}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/projects", s.handleProjects)
	mux.HandleFunc("/api/meta", s.handleMeta)
	mux.Handle("/", http.FileServer(http.FS(s.staticFS)))
	return mux
}

func (s *Server) handleProjects(w http.ResponseWriter, r *http.Request) {
	// summary_cmd is gone, so the enricher can never be configured and its cache
	// is never worth loading or saving. The dependency itself is removed in a
	// later step; keeping Build's signature untouched here confines this change
	// to what dropping the setting requires.
	cachePath := filepath.Join(s.root, "projstat", ".cache", "summaries.json")
	e := enrich.New("", cachePath)
	projects := Build(s.cfg, s.root, e, time.Now().Unix())
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(projects)
}

func (s *Server) handleMeta(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(s.meta)
}

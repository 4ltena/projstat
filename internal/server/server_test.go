package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"github.com/4ltena/projstat/internal/config"
	"github.com/4ltena/projstat/internal/model"
)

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
	srv := New(root, static, cfg, Meta{Version: "test"})
	// The handler reads the cache and never scans. Start would prime it; this
	// test drives the same refresh directly instead of racing a ticker.
	srv.cache.refresh(cfg, root, time.Now().Unix(), true, 1)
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

func TestAPIMeta(t *testing.T) {
	root := t.TempDir()
	mkfile(t, filepath.Join(root, "projects.toml"), "[settings]\nport = 7777\n")
	cfg, err := config.Load(filepath.Join(root, "projects.toml"), root)
	if err != nil {
		t.Fatal(err)
	}
	srv := New(root, fstest.MapFS{}, cfg, Meta{Version: "1.2.3", Commit: "abc1234", Date: "2026-06-25"})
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

package server

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/4ltena/projstat/internal/config"
	"github.com/4ltena/projstat/internal/eventstore"
	"github.com/4ltena/projstat/internal/model"
)

// fingerprintPaths are stat'ed on every tick. They are the only things that can
// change a project's classification, and stat costs nothing next to fork+exec.
var fingerprintPaths = []string{
	".superpowers/sdd/progress.md",
	".superpowers/sdd/finalfix-report.md",
	"docs/superpowers/specs",
	"docs/superpowers/plans",
	".git/HEAD",
	".git/index",
	"README.md",
}

// Fingerprint summarizes a project's mutable state using stat only.
//
// Recomputing a project costs two git processes (~25ms). Doing that for every
// project on a 1s tick would overrun the tick: 29 repos measured at ~0.7s.
// So the tick stats, and only a changed fingerprint earns a recompute.
func Fingerprint(abs string) string {
	var b []byte
	add := func(p string) {
		fi, err := os.Stat(p)
		if err != nil {
			b = append(b, '-')
			return
		}
		b = append(b, fmt.Sprintf("%d:%d;", fi.ModTime().UnixNano(), fi.Size())...)
	}
	add(abs)
	for _, rel := range fingerprintPaths {
		add(filepath.Join(abs, rel))
	}
	return string(b)
}

type cache struct {
	mu     sync.RWMutex
	byPath map[string]model.Project
	fps    map[string]string
	order  []string
}

func newCache() *cache {
	return &cache{byPath: map[string]model.Project{}, fps: map[string]string{}}
}

func (c *cache) snapshot() []model.Project {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]model.Project, 0, len(c.order))
	for _, p := range c.order {
		if v, ok := c.byPath[p]; ok {
			out = append(out, v)
		}
	}
	return out
}

// track fixes a project's position in the served order. It is called from the
// single producer goroutine in refresh, in configured order, so the board keeps
// projects.toml's order. Recording the order in put instead would hand it to
// whichever worker finished first.
func (c *cache) track(path string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, p := range c.order {
		if p == path {
			return
		}
	}
	c.order = append(c.order, path)
}

// put stores a freshly built project, carrying the event layer's Live flag over
// from the previous record.
//
// buildOne belongs to the scan layer and knows nothing about sessions, so every
// project it returns has Live=false. Taking that at face value would let the
// 30s full sweep blank every LIVE badge, and reloadSessions would not put them
// back: it only calls setLive when the derived session state *changes*, and a
// session that is merely open does not change. The two layers own disjoint
// fields — scan owns Stage/SubStage/Confidence, the event layer owns Live —
// and neither may overwrite the other's.
func (c *cache) put(p model.Project, fp string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p.Live = c.byPath[p.Path].Live
	c.byPath[p.Path] = p
	c.fps[p.Path] = fp
}

func (c *cache) fingerprint(path string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.fps[path]
}

// setLive marks which projects currently have an open session. Nothing else on
// the project record may be written from the event layer.
func (c *cache) setLive(live map[string]bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for path, p := range c.byPath {
		p.Live = live[path]
		c.byPath[path] = p
	}
}

// refresh recomputes the projects whose fingerprint moved. workers bounds the
// number of concurrent git invocations.
func (c *cache) refresh(cfg config.Config, root string, now int64, force bool, workers int) (changed int) {
	type job struct {
		pc config.Project
		fp string
	}
	jobs := make(chan job)
	var wg sync.WaitGroup
	var mu sync.Mutex

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				p := buildOne(j.pc, root, now)
				c.put(p, j.fp)
				mu.Lock()
				changed++
				mu.Unlock()
			}
		}()
	}

	for _, pc := range cfg.Projects {
		abs := filepath.Join(root, filepath.FromSlash(pc.Path))
		fp := Fingerprint(abs)
		c.track(pc.Path)
		if !force && fp == c.fingerprint(pc.Path) {
			continue
		}
		jobs <- job{pc: pc, fp: fp}
	}
	close(jobs)
	wg.Wait()
	return changed
}

// Start runs the two loops: a cheap stat tick and a slow full sweep. It returns
// once ctx is done.
func (s *Server) Start(ctx context.Context) {
	s.cache.refresh(s.cfg, s.root, time.Now().Unix(), true, 8) // prime
	s.publish()

	fast := time.NewTicker(time.Second)
	slow := time.NewTicker(30 * time.Second)
	events := time.NewTicker(time.Second)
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
			if n := s.cache.refresh(s.cfg, s.root, time.Now().Unix(), false, 4); n > 0 {
				s.publish()
			}
		case <-slow.C:
			if n := s.cache.refresh(s.cfg, s.root, time.Now().Unix(), true, 8); n > 0 {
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

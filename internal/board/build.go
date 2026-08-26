// Package board owns the fingerprinted project table and its recomputation.
// The server serves it over HTTP; the TUI subscribes to it directly. Neither
// owns the recomputation itself.
package board

import (
	"os"
	"path/filepath"

	"github.com/4ltena/projstat/internal/classify"
	"github.com/4ltena/projstat/internal/config"
	"github.com/4ltena/projstat/internal/model"
	"github.com/4ltena/projstat/internal/scan"
)

// Build scans and classifies every configured project.
func Build(cfg config.Config, root string, nowUnix int64) []model.Project {
	out := make([]model.Project, 0, len(cfg.Projects))
	for _, pc := range cfg.Projects {
		out = append(out, buildOne(pc, root, nowUnix))
	}
	return out
}

// buildOne is the per-project entry point. The server recomputes single
// projects when their fingerprint changes, so this must exist separately from
// the all-projects loop.
func buildOne(pc config.Project, root string, nowUnix int64) model.Project {
	abs := filepath.Join(root, filepath.FromSlash(pc.Path))
	name := pc.Name
	if name == "" {
		name = filepath.Base(pc.Path)
	}
	p := model.Project{Path: pc.Path, Name: name, Category: pc.Category}

	if _, err := os.Stat(abs); err != nil {
		// missing path → mark unknown, keep scanning others
		p.Stage = model.StagePlanning
		p.SubStage = "不明（要確認）"
		return p
	}

	s := scan.Collect(abs)
	p.Signals = s
	res := classify.Classify(s, nowUnix)
	if ov := model.Stage(pc.StageOverride); ov != "" {
		res.Stage = ov
		res.SubStage = classify.DefaultSubStage(ov)
	}
	p.Stage, p.SubStage = res.Stage, res.SubStage
	return p
}

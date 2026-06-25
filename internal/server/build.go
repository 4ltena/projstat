package server

import (
	"os"
	"path/filepath"

	"github.com/4ltena/projstat/internal/classify"
	"github.com/4ltena/projstat/internal/config"
	"github.com/4ltena/projstat/internal/enrich"
	"github.com/4ltena/projstat/internal/model"
)

// Build scans, classifies, and (optionally) summarizes every configured project.
func Build(cfg config.Config, root string, e *enrich.Enricher, nowUnix int64) []model.Project {
	out := make([]model.Project, 0, len(cfg.Projects))
	for _, pc := range cfg.Projects {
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
			p.Confidence = model.ConfLow
			out = append(out, p)
			continue
		}

		s := scanCollect(abs)
		p.Signals = s
		res := classify.Classify(s, nowUnix)
		if ov := model.Stage(pc.StageOverride); ov != "" {
			res.Stage = ov
			res.SubStage = classify.DefaultSubStage(ov)
			res.Confidence = model.ConfHigh
		}
		p.Stage, p.SubStage, p.Confidence = res.Stage, res.SubStage, res.Confidence
		p.Summary = e.Summarize(pc.Path, excerpt(abs, s))
		out = append(out, p)
	}
	return out
}

// scanCollect is a thin seam over scan.Collect (kept separate so tests of Build
// don't need to fake the filesystem beyond real fixtures).
func scanCollect(abs string) model.Signals {
	return scanPkgCollect(abs)
}

// excerpt gathers the opening text of the latest spec/plan/progress for the LLM.
func excerpt(abs string, s model.Signals) string {
	var parts []string
	add := func(rel string) {
		if b, err := os.ReadFile(filepath.Join(abs, rel)); err == nil {
			parts = append(parts, head(string(b), 800))
		}
	}
	if s.HasProgress {
		add(".superpowers/sdd/progress.md")
	}
	if latest := latestFile(filepath.Join(abs, "docs/superpowers/plans")); latest != "" {
		parts = append(parts, head(readFile(latest), 800))
	}
	if latest := latestFile(filepath.Join(abs, "docs/superpowers/specs")); latest != "" {
		parts = append(parts, head(readFile(latest), 800))
	}
	return joinNonEmpty(parts)
}

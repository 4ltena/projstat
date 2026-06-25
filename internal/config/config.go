// Package config loads projects.toml, generating it from a directory scan
// when absent.
package config

import (
	"os"
	"path/filepath"
	"sort"

	"github.com/BurntSushi/toml"
)

type Settings struct {
	Port       int    `toml:"port"`
	SummaryCmd string `toml:"summary_cmd"`
}

type Project struct {
	Path          string `toml:"path"`
	Name          string `toml:"name"`
	Category      string `toml:"category"`
	StageOverride string `toml:"stage_override"`
}

type Config struct {
	Settings Settings  `toml:"settings"`
	Projects []Project `toml:"project"`
}

const defaultPort = 7777

// projectMarkers indicate a directory is itself a project.
var projectMarkers = []string{
	".git", "go.mod", "package.json", "Cargo.toml", "pyproject.toml",
	"requirements.txt", "README.md", "README.markdown",
	"docs/superpowers", ".superpowers",
	"CLAUDE.md", "claude.md", "Claude.md",
}

func hasMarker(dir string) bool {
	for _, m := range projectMarkers {
		if _, err := os.Stat(filepath.Join(dir, m)); err == nil {
			return true
		}
	}
	return false
}

// Load reads tomlPath; if it does not exist, it generates from root, writes
// the file, and returns the generated config.
func Load(tomlPath, root string) (Config, error) {
	if _, err := os.Stat(tomlPath); os.IsNotExist(err) {
		cfg := Generate(root)
		if err := Save(cfg, tomlPath); err != nil {
			return cfg, err
		}
		return cfg, nil
	}
	var cfg Config
	if _, err := toml.DecodeFile(tomlPath, &cfg); err != nil {
		return cfg, err
	}
	if cfg.Settings.Port == 0 {
		cfg.Settings.Port = defaultPort
	}
	return cfg, nil
}

// Generate scans root one or two levels deep. A top-level dir with project
// markers becomes a project; otherwise it is treated as a category and its
// immediate children are scanned.
func Generate(root string) Config {
	cfg := Config{Settings: Settings{Port: defaultPort}}
	top, err := os.ReadDir(root)
	if err != nil {
		return cfg
	}
	for _, e := range top {
		if !e.IsDir() || skipDir(e.Name()) {
			continue
		}
		dir := filepath.Join(root, e.Name())
		if hasMarker(dir) {
			cfg.Projects = append(cfg.Projects, Project{Path: e.Name(), Name: e.Name()})
			continue
		}
		// treat as category: scan its immediate children
		children, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, c := range children {
			if !c.IsDir() || skipDir(c.Name()) {
				continue
			}
			if hasMarker(filepath.Join(dir, c.Name())) {
				cfg.Projects = append(cfg.Projects, Project{
					Path:     filepath.ToSlash(filepath.Join(e.Name(), c.Name())),
					Name:     c.Name(),
					Category: e.Name(),
				})
			}
		}
	}
	sort.Slice(cfg.Projects, func(i, j int) bool {
		return cfg.Projects[i].Path < cfg.Projects[j].Path
	})
	return cfg
}

func skipDir(name string) bool {
	switch name {
	case ".git", ".cache", "node_modules", ".DS_Store", "projstat":
		return true
	}
	return len(name) > 0 && name[0] == '.'
}

// Save writes cfg to tomlPath.
func Save(cfg Config, tomlPath string) error {
	f, err := os.Create(tomlPath)
	if err != nil {
		return err
	}
	defer f.Close()
	return toml.NewEncoder(f).Encode(cfg)
}

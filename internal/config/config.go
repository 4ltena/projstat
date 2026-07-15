// Package config loads projects.toml, generating it from a directory scan
// when absent.
package config

import (
	"os"
	"path/filepath"
	"sort"

	"github.com/BurntSushi/toml"
)

type TerminalConfig struct {
	Enabled     bool `toml:"enabled"`
	IdleMinutes int  `toml:"idle_minutes"`
	Max         int  `toml:"max"`
}

type TranscriptConfig struct {
	Titles bool `toml:"titles"`
}

type Settings struct {
	Port        int              `toml:"port"`
	Terminal    TerminalConfig   `toml:"terminal"`
	Transcripts TranscriptConfig `toml:"transcripts"`
}

// defaults returns the settings used before any file is read. Decoding into a
// pre-filled struct is what lets `enabled = false` be honoured: TOML cannot
// distinguish an absent bool from a false one, so a post-hoc "if !Enabled then
// default to true" would silently ignore the user's explicit off switch.
func defaults() Settings {
	return Settings{
		Port:        defaultPort,
		Terminal:    TerminalConfig{Enabled: true, IdleMinutes: 60, Max: 8},
		Transcripts: TranscriptConfig{Titles: true},
	}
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
	cfg := Config{Settings: defaults()}
	if _, err := toml.DecodeFile(tomlPath, &cfg); err != nil {
		return cfg, err
	}
	if cfg.Settings.Port == 0 {
		cfg.Settings.Port = defaultPort
	}
	if cfg.Settings.Terminal.IdleMinutes <= 0 {
		cfg.Settings.Terminal.IdleMinutes = 60
	}
	if cfg.Settings.Terminal.Max <= 0 {
		cfg.Settings.Terminal.Max = 8
	}
	return cfg, nil
}

// Generate scans root one or two levels deep. A top-level dir with project
// markers becomes a project; otherwise it is treated as a category and its
// immediate children are scanned.
func Generate(root string) Config {
	cfg := Config{Settings: defaults()}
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

// NotifyConfig lives in the state home, not in projects.toml: the hook process
// runs from an arbitrary cwd and does not know the scan root.
type NotifyConfig struct {
	Enabled        bool     `toml:"enabled"`
	Events         []string `toml:"events"`
	MinTurnSeconds int      `toml:"min_turn_seconds"`
	Mute           []string `toml:"mute"`
	Sound          string   `toml:"sound"`
	NotifyCmd      string   `toml:"notify_cmd"`
	RetentionDays  int      `toml:"retention_days"`
}

type notifyFile struct {
	Notify NotifyConfig `toml:"notify"`
}

// DefaultNotify returns the settings used when config.toml is absent.
func DefaultNotify() NotifyConfig {
	return NotifyConfig{
		Enabled:        true,
		Events:         []string{"Notification", "Stop", "StopFailure", "SessionEnd"},
		MinTurnSeconds: 30,
		Sound:          "Glass",
		RetentionDays:  30,
	}
}

// LoadNotify reads path, falling back to defaults on any failure. It never
// returns an error: a broken config must not stop the hook from notifying.
func LoadNotify(path string) NotifyConfig {
	n := DefaultNotify()
	var f notifyFile
	f.Notify = n
	if _, err := toml.DecodeFile(path, &f); err != nil {
		return n
	}
	if len(f.Notify.Events) == 0 {
		f.Notify.Events = n.Events
	}
	if f.Notify.RetentionDays <= 0 {
		f.Notify.RetentionDays = n.RetentionDays
	}
	return f.Notify
}

// ShouldNotify decides whether this event earns a banner.
func (n NotifyConfig) ShouldNotify(evName, reason string, turnSeconds int, proj string) bool {
	if !n.Enabled {
		return false
	}
	if !contains(n.Events, evName) {
		return false
	}
	if contains(n.Mute, proj) {
		return false
	}
	switch evName {
	case "Stop":
		// A confirmation question and a plan proposal both end in Stop. Only
		// tell the user about turns they actually waited on.
		return turnSeconds >= n.MinTurnSeconds
	case "SessionEnd":
		// /clear and /resume fire SessionEnd but the work continues.
		return reason != "clear" && reason != "resume"
	}
	return true
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

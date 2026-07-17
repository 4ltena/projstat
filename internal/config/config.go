// Package config loads projects.toml and combines its explicit projects with
// projects discovered from agent instruction files.
package config

import (
	"os"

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

// Load reads explicit settings and projects, discovers instruction-defined
// projects, and returns their effective union. It is deliberately read-only:
// a missing projects.toml is not created.
func Load(tomlPath, root string) (Config, error) {
	cfg, _, err := Inspect(tomlPath, root)
	return cfg, err
}

// LoadFile reads projects.toml without scanning or writing anything. A missing
// file is a valid zero-configuration setup and returns defaults.
func LoadFile(tomlPath string) (Config, error) {
	cfg := Config{Settings: defaults()}
	if _, err := os.Stat(tomlPath); err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, err
	}
	if _, err := toml.DecodeFile(tomlPath, &cfg); err != nil {
		return cfg, err
	}
	applyDefaults(&cfg.Settings)
	return cfg, nil
}

func applyDefaults(settings *Settings) {
	if settings.Port == 0 {
		settings.Port = defaultPort
	}
	if settings.Terminal.IdleMinutes <= 0 {
		settings.Terminal.IdleMinutes = 60
	}
	if settings.Terminal.Max <= 0 {
		settings.Terminal.Max = 8
	}
}

// Generate returns instruction-defined projects using default settings. It is
// retained as a discovery convenience; unlike the old implementation it never
// writes projects.toml and recognizes only CLAUDE.md and AGENTS.md markers.
func Generate(root string) Config {
	discovery := Discover(root)
	cfg, _, _ := Resolve(root, Config{Settings: defaults()}, discovery)
	return cfg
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

// Package paths resolves where projstat keeps machine-local state.
//
// The hook process runs from an arbitrary cwd and does not know the scan root,
// so state cannot live under it. Keeping state out of the scan root also avoids
// writing an event log into a Dropbox/iCloud-synced directory.
package paths

import (
	"os"
	"path/filepath"
)

// StateHome returns $PROJSTAT_HOME, or os.UserConfigDir()/projstat.
func StateHome() (string, error) {
	if h := os.Getenv("PROJSTAT_HOME"); h != "" {
		return h, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "projstat"), nil
}

// EventsDir returns the directory holding the JSONL segments.
func EventsDir(stateHome string) string { return filepath.Join(stateHome, "events") }

// ConfigPath returns the path of the hook/notification config file.
func ConfigPath(stateHome string) string { return filepath.Join(stateHome, "config.toml") }

// TokenPath returns the file holding the terminal API token.
func TokenPath(stateHome string) string { return filepath.Join(stateHome, "token") }

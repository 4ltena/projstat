package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/4ltena/projstat/internal/eventstore"
	"github.com/4ltena/projstat/internal/hooksetup"
	"github.com/4ltena/projstat/internal/paths"
)

func defaultSettingsPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude", "settings.json")
}

// hookExe is the command written into settings.json. PATH is preferred so a
// Homebrew upgrade does not leave a version-pinned absolute path behind; the
// absolute path is only used when PATH would resolve to a different binary.
func hookExe() string {
	self, err := os.Executable()
	if err != nil {
		return "projstat"
	}
	found, err := exec.LookPath("projstat")
	if err != nil {
		return ownable(self)
	}
	fiSelf, err1 := os.Stat(self)
	fiPath, err2 := os.Stat(found)
	if err1 == nil && err2 == nil && os.SameFile(fiSelf, fiPath) {
		return "projstat"
	}
	return ownable(self)
}

// ownable keeps install and uninstall symmetric.
//
// hooksetup identifies our entries by looking for hooksetup.CommandPrefix
// ("projstat hook") inside the command string, so an executable path that does
// not end in "projstat" would be written as an entry that Installed cannot
// count and Remove cannot delete: an orphan hook the user could not uninstall.
// Rather than write something we cannot take back, fall back to the PATH name.
// A binary named projstat — the only one an installed copy ever has — is
// returned unchanged, absolute path and all.
func ownable(exe string) string {
	if strings.Contains(exe+" hook", hooksetup.CommandPrefix) {
		return exe
	}
	return "projstat"
}

func runHooks(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: projstat hooks <install|uninstall|status> [--settings=PATH] [--dry-run] [--print]")
		return 2
	}
	sub := args[0]

	fs := flag.NewFlagSet("hooks", flag.ContinueOnError)
	fs.SetOutput(stderr)
	settings := fs.String("settings", defaultSettingsPath(), "path to settings.json")
	dryRun := fs.Bool("dry-run", false, "show what would change, write nothing")
	printOnly := fs.Bool("print", false, "print the hooks block and exit")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}

	if *printOnly {
		b, err := hooksetup.DesiredJSON(hookExe())
		if err != nil {
			fmt.Fprintf(stderr, "projstat: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, string(b))
		return 0
	}

	cur, mode, err := readSettings(*settings)
	if err != nil {
		fmt.Fprintf(stderr, "projstat: %v\n", err)
		return 1
	}

	switch sub {
	case "status":
		n := hooksetup.Installed(cur)
		if n == 0 {
			fmt.Fprintf(stdout, "フックは未導入です (%s)\n", *settings)
			fmt.Fprintln(stdout, "導入するには: projstat hooks install")
			return 0
		}
		fmt.Fprintf(stdout, "フックは導入済みです。%d エントリ (%s)\n", n, *settings)
		return 0

	case "install", "uninstall":
		var next []byte
		if sub == "install" {
			next, err = hooksetup.Merge(cur, hookExe())
		} else {
			next, err = hooksetup.Remove(cur)
		}
		if err != nil {
			fmt.Fprintf(stderr, "projstat: %v\n", err)
			return 1
		}
		if *dryRun {
			fmt.Fprintf(stdout, "--- 現在 %s\n", *settings)
			fmt.Fprintf(stdout, "+++ 適用後（--dry-run のため書き込みません）\n")
			fmt.Fprintln(stdout, string(next))
			return 0
		}
		if err := writeSettings(*settings, next, mode, stdout); err != nil {
			fmt.Fprintf(stderr, "projstat: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "%s を更新しました。%d エントリ\n", *settings, hooksetup.Installed(next))
		fmt.Fprintln(stdout, "Claude Code を再起動すると反映されます。")
		return 0
	}

	fmt.Fprintf(stderr, "projstat: unknown subcommand %q\n", sub)
	return 2
}

func readSettings(path string) ([]byte, os.FileMode, error) {
	if path == "" {
		return nil, 0, fmt.Errorf("cannot locate settings.json; pass --settings=PATH")
	}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return []byte(`{}`), 0o644, nil
	}
	if err != nil {
		return nil, 0, err
	}
	fi, err := os.Stat(path)
	if err != nil {
		return nil, 0, err
	}
	return b, fi.Mode().Perm(), nil
}

// writeSettings backs up, writes atomically, then verifies. A settings.json we
// corrupted would break every Claude Code session on the machine, so the
// failure path restores from the backup rather than leaving the wreckage.
func writeSettings(path string, data []byte, mode os.FileMode, stdout io.Writer) error {
	if !json.Valid(data) {
		return fmt.Errorf("refusing to write invalid JSON to %s", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}

	backup := ""
	if old, err := os.ReadFile(path); err == nil {
		backup = fmt.Sprintf("%s.bak-%s", path, time.Now().UTC().Format("20060102T150405Z"))
		if err := os.WriteFile(backup, old, mode); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "バックアップ: %s\n", backup)
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".projstat-settings-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, mode); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}

	back, err := os.ReadFile(path)
	if err != nil || !json.Valid(back) {
		if backup != "" {
			if b, rerr := os.ReadFile(backup); rerr == nil {
				_ = os.WriteFile(path, b, mode)
			}
		}
		return fmt.Errorf("wrote %s but it did not read back as valid JSON; restored from backup", path)
	}
	return nil
}

func runPurge(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("purge", flag.ContinueOnError)
	fs.SetOutput(stderr)
	yes := fs.Bool("yes", false, "delete without asking")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	home, err := paths.StateHome()
	if err != nil {
		fmt.Fprintf(stderr, "projstat: %v\n", err)
		return 1
	}
	dir := paths.EventsDir(home)
	if !*yes {
		fmt.Fprintf(stdout, "%s のイベントログをすべて削除します。実行するには --yes を付けてください。\n", dir)
		return 0
	}
	if err := os.RemoveAll(dir); err != nil {
		fmt.Fprintf(stderr, "projstat: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "%s を削除しました。\n", dir)
	return 0
}

// pruneEvents drops expired segments. main calls it before serving; the server
// repeats it hourly for a dashboard that stays up for weeks.
func pruneEvents(dir string, retentionDays int) {
	if _, err := eventstore.Prune(dir, time.Now(), retentionDays); err != nil {
		fmt.Fprintf(os.Stderr, "projstat: prune: %v\n", err)
	}
}

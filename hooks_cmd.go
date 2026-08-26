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

// hookCommandStatus is the filesystem status of one distinct command string
// registered in settings.json for our hooks (hooksetup.RegisteredCommands).
// It is read-only: `hooks status` only stats and compares, it never touches
// settings.json or the registered binary.
type hookCommandStatus struct {
	Command    string `json:"command"`              // e.g. "/path/to/projstat hook"
	Path       string `json:"path"`                 // command minus the " hook" suffix
	ResolveErr string `json:"resolveErr,omitempty"` // e.g. not found on PATH
	Exists     bool   `json:"exists"`
	Executable bool   `json:"executable"`
	ModUnix    int64  `json:"modUnix,omitempty"`
	StatErr    string `json:"statErr,omitempty"`
	// SameAsRunning/OlderThanRunning/AgeDeltaSeconds compare this entry
	// against the binary currently running (os.Executable()). Neither side is
	// assumed correct — only the fact of the difference and its direction is
	// reported.
	SameAsRunning    bool  `json:"sameAsRunning"`
	OlderThanRunning bool  `json:"olderThanRunning,omitempty"`
	AgeDeltaSeconds  int64 `json:"ageDeltaSeconds,omitempty"`
}

// eventLogStatus is the read-only state of the hook event log: whether the
// state home and events directory exist, how many segments and events they
// hold, and how long ago the most recent event landed.
type eventLogStatus struct {
	StateHome           string `json:"stateHome,omitempty"`
	StateHomeErr        string `json:"stateHomeErr,omitempty"`
	EventsDir           string `json:"eventsDir,omitempty"`
	EventsDirExists     bool   `json:"eventsDirExists"`
	SegmentCount        int    `json:"segmentCount"`
	EventCount          int    `json:"eventCount"`
	LastEventUnix       int64  `json:"lastEventUnix,omitempty"`
	LastEventAgoSeconds int64  `json:"lastEventAgoSeconds,omitempty"`
	ReadErr             string `json:"readErr,omitempty"`
}

// hooksStatusReport is the full `hooks status` report, text or JSON. Every
// field degrades independently on failure (a missing state home, an
// unreadable events directory, an os.Executable() failure) rather than
// failing the whole report.
type hooksStatusReport struct {
	SettingsPath     string               `json:"settingsPath"`
	Registered       int                  `json:"registered"`
	Commands         []hookCommandStatus  `json:"commands,omitempty"`
	CommandsDisagree bool                 `json:"commandsDisagree"`
	RunningExe       string               `json:"runningExe,omitempty"`
	RunningExeErr    string               `json:"runningExeErr,omitempty"`
	EventLog         eventLogStatus       `json:"eventLog"`
	// Finding is the one-sentence combination check: hooks registered but
	// zero events ever recorded. Empty when that combination does not hold.
	Finding string `json:"finding,omitempty"`
}

// buildHooksStatusReport assembles the full status report from settings.json
// bytes already read by the caller and the current time. It touches the
// filesystem (stat on registered command paths, os.Executable, the event
// log) but never writes anything.
func buildHooksStatusReport(settingsPath string, cur []byte, now time.Time) hooksStatusReport {
	rep := hooksStatusReport{
		SettingsPath: settingsPath,
		Registered:   hooksetup.Installed(cur),
	}

	self, err := os.Executable()
	var selfInfo os.FileInfo
	if err != nil {
		rep.RunningExeErr = err.Error()
	} else {
		rep.RunningExe = self
		if fi, statErr := os.Stat(self); statErr == nil {
			selfInfo = fi
		}
	}

	cmds := hooksetup.RegisteredCommands(cur)
	rep.CommandsDisagree = len(cmds) > 1
	for _, cmd := range cmds {
		rep.Commands = append(rep.Commands, buildHookCommandStatus(cmd, selfInfo))
	}

	rep.EventLog = buildEventLogStatus(now)
	rep.Finding = hooksStatusFinding(rep)
	return rep
}

// buildHookCommandStatus resolves and stats one registered command string,
// then compares it against selfInfo (the currently running binary's stat, or
// nil when that was unavailable). It never assumes which side is correct.
func buildHookCommandStatus(cmd string, selfInfo os.FileInfo) hookCommandStatus {
	st := hookCommandStatus{Command: cmd}
	path := strings.TrimSuffix(cmd, " hook")
	st.Path = path

	resolved := path
	if !strings.ContainsRune(path, filepath.Separator) {
		// A bare name (e.g. "projstat") is resolved through PATH the same
		// way the shell that launches the hook would resolve it.
		found, err := exec.LookPath(path)
		if err != nil {
			st.ResolveErr = err.Error()
			return st
		}
		resolved = found
	}

	fi, err := os.Stat(resolved)
	if err != nil {
		st.StatErr = err.Error()
		return st
	}
	st.Exists = true
	st.Executable = fi.Mode().Perm()&0o111 != 0
	st.ModUnix = fi.ModTime().Unix()

	if selfInfo == nil {
		return st
	}
	if os.SameFile(fi, selfInfo) {
		st.SameAsRunning = true
		return st
	}
	if fi.ModTime().Before(selfInfo.ModTime()) {
		st.OlderThanRunning = true
		st.AgeDeltaSeconds = int64(selfInfo.ModTime().Sub(fi.ModTime()).Seconds())
	} else {
		st.AgeDeltaSeconds = int64(fi.ModTime().Sub(selfInfo.ModTime()).Seconds())
	}
	return st
}

// buildEventLogStatus reports the event log's read-only state. Every failure
// here — no PROJSTAT_HOME/UserConfigDir, no events directory, an unreadable
// segment — degrades one field rather than erroring: the same non-fatal
// posture runHealth's sessionStatuses already uses for this same log.
func buildEventLogStatus(now time.Time) eventLogStatus {
	st := eventLogStatus{}
	home, err := paths.StateHome()
	if err != nil {
		st.StateHomeErr = err.Error()
		return st
	}
	st.StateHome = home

	dir := paths.EventsDir(home)
	st.EventsDir = dir
	if _, err := os.Stat(dir); err != nil {
		if !os.IsNotExist(err) {
			st.ReadErr = err.Error()
		}
		return st
	}
	st.EventsDirExists = true

	segs, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	st.SegmentCount = len(segs)

	evs, _, err := eventstore.ReadAll(dir)
	if err != nil {
		st.ReadErr = err.Error()
		return st
	}
	st.EventCount = len(evs)

	var last int64
	for _, e := range evs {
		if e.TS > last {
			last = e.TS
		}
	}
	if last > 0 {
		st.LastEventUnix = last
		st.LastEventAgoSeconds = int64(now.Sub(time.Unix(last, 0)).Seconds())
	}
	return st
}

// hooksStatusFinding is item 5: hooks registered but zero events ever
// recorded is the finding that matters, and it must be stated as one
// sentence rather than left to be inferred from the separate facts above.
// Empty when the combination does not hold (nothing registered, or events
// exist).
func hooksStatusFinding(rep hooksStatusReport) string {
	if rep.Registered == 0 || rep.EventLog.EventCount > 0 {
		return ""
	}
	cause := "原因は特定できませんでした"
	binaryRef := "登録先バイナリ"
	if len(rep.Commands) > 0 {
		c := rep.Commands[0]
		binaryRef = fmt.Sprintf("登録先バイナリ（%s）", c.Path)
		switch {
		case c.StatErr != "" || c.ResolveErr != "":
			cause = "登録先のコマンドが見つかりません（削除または未ビルドの可能性）"
		case c.OlderThanRunning:
			cause = fmt.Sprintf("%sが実行中のバイナリより%s古く、イベント記録ロジックを含む前のビルドのままの可能性があります",
				binaryRef, humanAge(time.Duration(c.AgeDeltaSeconds)*time.Second))
		}
	}
	return fmt.Sprintf(
		"フックは%d件登録されていますが、イベントは一度も記録されていません。%s。確認: %sの更新日時と、直近のビルド日時を見比べてください（実行はせず確認のみ）。",
		rep.Registered, cause, binaryRef,
	)
}

// humanAge renders d as a coarse Japanese age string. hook.go's humanDuration
// tops out at hours (it formats an in-session turn length); this command
// compares binary and event timestamps that can be weeks old, so it also
// carries days.
func humanAge(d time.Duration) string {
	if d < 0 {
		d = -d
	}
	sec := int64(d.Seconds())
	if sec < 60 {
		return fmt.Sprintf("%d秒", sec)
	}
	min := sec / 60
	if min < 60 {
		return fmt.Sprintf("%d分", min)
	}
	hours := min / 60
	if hours < 24 {
		return fmt.Sprintf("%d時間%d分", hours, min%60)
	}
	days := hours / 24
	return fmt.Sprintf("%d日%d時間", days, hours%24)
}

// renderHooksStatus writes the text form of a hooksStatusReport. The
// registration line matches the existing wording exactly (n==0 vs n>0); every
// line below it is new.
func renderHooksStatus(w io.Writer, rep hooksStatusReport) {
	if rep.Registered == 0 {
		fmt.Fprintf(w, "フックは未導入です (%s)\n", rep.SettingsPath)
		fmt.Fprintln(w, "導入するには: projstat hooks install")
	} else {
		fmt.Fprintf(w, "フックは導入済みです。%d エントリ (%s)\n", rep.Registered, rep.SettingsPath)
	}

	if len(rep.Commands) > 0 {
		fmt.Fprintln(w, "\n登録先コマンド:")
		for _, c := range rep.Commands {
			renderHookCommandStatus(w, c)
		}
		if rep.CommandsDisagree {
			fmt.Fprintf(w, "  警告: エントリごとにコマンドが一致していません（%d 種類）\n", len(rep.Commands))
		}
	}

	if rep.RunningExeErr != "" {
		fmt.Fprintf(w, "\n実行中のバイナリの取得に失敗しました: %s\n", rep.RunningExeErr)
	} else if rep.RunningExe != "" {
		fmt.Fprintf(w, "\n実行中のバイナリ: %s\n", rep.RunningExe)
	}

	fmt.Fprintln(w, "\nイベントログ:")
	renderEventLogStatus(w, rep.EventLog)

	if rep.Finding != "" {
		fmt.Fprintf(w, "\n★ %s\n", rep.Finding)
	}
}

func renderHookCommandStatus(w io.Writer, c hookCommandStatus) {
	if c.ResolveErr != "" {
		fmt.Fprintf(w, "  %s — PATH 上に見つかりません: %s\n", c.Command, c.ResolveErr)
		return
	}
	if c.StatErr != "" {
		fmt.Fprintf(w, "  %s — 存在しません: %s\n", c.Command, c.StatErr)
		return
	}
	exe := "不可"
	if c.Executable {
		exe = "可"
	}
	mod := time.Unix(c.ModUnix, 0).UTC().Format("2006-01-02 15:04:05 UTC")
	fmt.Fprintf(w, "  %s — 存在: あり, 実行可能: %s, 更新日時: %s\n", c.Command, exe, mod)
	switch {
	case c.SameAsRunning:
		fmt.Fprintln(w, "    実行中のバイナリと同一です。")
	case c.OlderThanRunning:
		fmt.Fprintf(w, "    実行中のバイナリより %s 古いです。\n", humanAge(time.Duration(c.AgeDeltaSeconds)*time.Second))
	case c.AgeDeltaSeconds > 0:
		fmt.Fprintf(w, "    実行中のバイナリより %s 新しいです。\n", humanAge(time.Duration(c.AgeDeltaSeconds)*time.Second))
	default:
		fmt.Fprintln(w, "    実行中のバイナリとは別ファイルです（更新日時は同一）。")
	}
}

func renderEventLogStatus(w io.Writer, ev eventLogStatus) {
	if ev.StateHomeErr != "" {
		fmt.Fprintf(w, "  state home の取得に失敗しました: %s\n", ev.StateHomeErr)
		return
	}
	fmt.Fprintf(w, "  state home: %s\n", ev.StateHome)
	fmt.Fprintf(w, "  events dir: %s (存在: %s)\n", ev.EventsDir, yesNo(ev.EventsDirExists))
	if ev.ReadErr != "" {
		fmt.Fprintf(w, "  読み取りに失敗しました: %s\n", ev.ReadErr)
		return
	}
	fmt.Fprintf(w, "  セグメント数: %d, 総イベント数: %d\n", ev.SegmentCount, ev.EventCount)
	if ev.LastEventUnix > 0 {
		last := time.Unix(ev.LastEventUnix, 0).UTC().Format("2006-01-02 15:04:05 UTC")
		fmt.Fprintf(w, "  直近のイベント: %s（%s前）\n", last, humanAge(time.Duration(ev.LastEventAgoSeconds)*time.Second))
	} else {
		fmt.Fprintln(w, "  直近のイベント: なし")
	}
}

func yesNo(b bool) string {
	if b {
		return "あり"
	}
	return "なし"
}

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
//
// This check runs on exe before hooksetup builds the written command, so it
// never sees the shell quoting hooksetup.entry adds for a path containing a
// space — the plain CommandPrefix substring check is correct here regardless
// (the quote, if any, lands after this check, between exe and " hook").
// hooksetup's own ownership detection (isOurs/RegisteredCommands) is the one
// that has to tolerate that quoting, once the command is actually written.
func ownable(exe string) string {
	if strings.Contains(exe+" hook", hooksetup.CommandPrefix) {
		return exe
	}
	return "projstat"
}

func runHooks(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: projstat hooks <install|uninstall|status> [--settings=PATH] [--dry-run] [--print] [--json]")
		return 2
	}
	sub := args[0]

	fs := flag.NewFlagSet("hooks", flag.ContinueOnError)
	fs.SetOutput(stderr)
	settings := fs.String("settings", defaultSettingsPath(), "path to settings.json")
	dryRun := fs.Bool("dry-run", false, "show what would change, write nothing")
	printOnly := fs.Bool("print", false, "print the hooks block and exit")
	asJSON := fs.Bool("json", false, "status: print the full report as JSON")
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
		rep := buildHooksStatusReport(*settings, cur, time.Now())
		if *asJSON {
			enc := json.NewEncoder(stdout)
			enc.SetIndent("", "  ")
			if err := enc.Encode(rep); err != nil {
				fmt.Fprintf(stderr, "projstat: %v\n", err)
				return 1
			}
			return 0
		}
		renderHooksStatus(stdout, rep)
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

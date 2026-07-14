// Command projstat scans the projects directory, classifies each project's
// stage, and serves a local kanban dashboard.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/4ltena/projstat/internal/config"
	"github.com/4ltena/projstat/internal/paths"
	"github.com/4ltena/projstat/internal/server"
	"github.com/4ltena/projstat/web"
)

func main() {
	// Subcommands are dispatched before flag.Parse: the hook must never take
	// the server's code path, and the server's flags are not the hook's.
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "hook":
			// Always exit 0. See runHook.
			os.Exit(runHook(os.Args[2:], os.Stdin, os.Stderr))
		case "hooks":
			os.Exit(runHooks(os.Args[2:], os.Stdout, os.Stderr))
		case "purge":
			os.Exit(runPurge(os.Args[2:], os.Stdout, os.Stderr))
		case "sessions":
			os.Exit(runSessions(os.Args[2:], os.Stdout, os.Stderr))
		}
	}

	var (
		showVersion bool
		rootFlag    string
		noBrowser   bool
	)
	flag.BoolVar(&showVersion, "version", false, "print version and exit")
	flag.BoolVar(&showVersion, "v", false, "print version and exit (shorthand)")
	flag.StringVar(&rootFlag, "root", "", "projects root directory to scan (overrides PROJSTAT_ROOT)")
	flag.BoolVar(&noBrowser, "no-browser", false, "do not open the dashboard in a browser")
	flag.Parse()

	if showVersion {
		fmt.Println(versionString())
		return
	}

	root := mustResolveRoot(rootFlag)
	tomlPath := filepath.Join(root, "projects.toml")
	cfg, err := config.Load(tomlPath, root) // generates on first run
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	addr := fmt.Sprintf("127.0.0.1:%d", cfg.Settings.Port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("projstat: cannot listen on %s: %v\n"+
			"(is another projstat already running, or is port %d in use?)",
			addr, err, cfg.Settings.Port)
	}

	// The event log lives outside the scan root: the hook runs from an arbitrary
	// cwd and cannot know the root. A missing state home is not fatal — the board
	// still classifies projects, it just shows no sessions.
	eventsDir, retention := "", 0
	if home, err := paths.StateHome(); err != nil {
		log.Printf("projstat: cannot locate the state directory (%v); the session view will be empty", err)
	} else {
		eventsDir = paths.EventsDir(home)
		retention = config.LoadNotify(paths.ConfigPath(home)).RetentionDays
		pruneEvents(eventsDir, retention)
	}

	meta := server.Meta{Version: version, Commit: commit, Date: date}
	srv := server.New(root, web.Static, cfg, meta, server.Options{
		EventsDir:    eventsDir,
		Retention:    retention,
		SettingsPath: defaultSettingsPath(),
	})
	url := "http://" + addr

	// The server never scans on a request. Start owns recomputation: it primes
	// the cache, then ticks on stat fingerprints and on the event log.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go srv.Start(ctx)

	if shouldOpenBrowser(noBrowser, os.Getenv("CI"), stdoutIsTTY()) {
		go func() {
			time.Sleep(300 * time.Millisecond)
			openBrowser(url)
		}()
	}
	fmt.Printf("projstat: %d projects configured. serving %s\n", len(cfg.Projects), url)

	// No WriteTimeout: /api/stream is a long-lived SSE connection and any
	// WriteTimeout would sever it. ReadHeaderTimeout is the one we want.
	httpSrv := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(httpSrv.Serve(ln))
}

// mustResolveRoot applies precedence -root > PROJSTAT_ROOT > build-layout
// heuristic, and refuses to auto-scan the home directory when the root was not
// set explicitly (avoids generating projects.toml across $HOME for a downloaded
// or `go install`ed binary).
func mustResolveRoot(flagRoot string) string {
	exeDir := ""
	if exe, err := os.Executable(); err == nil {
		exeDir = filepath.Dir(exe)
	}
	cwd, _ := os.Getwd()
	root, explicit := resolveRootChoice(flagRoot, os.Getenv("PROJSTAT_ROOT"), exeDir, cwd)
	if !explicit {
		if home, err := os.UserHomeDir(); err == nil && home != "" &&
			filepath.Clean(root) == filepath.Clean(home) {
			log.Fatalf("projstat: refusing to auto-scan your home directory (%s).\n"+
				"Pass -root <projects-dir> or set PROJSTAT_ROOT to the directory that holds your projects.", home)
		}
	}
	return root
}

// shouldOpenBrowser reports whether to auto-open the dashboard: not when
// -no-browser is set, not under CI, and only when stdout is an interactive TTY.
func shouldOpenBrowser(noBrowser bool, ciEnv string, isTTY bool) bool {
	if noBrowser || ciEnv != "" {
		return false
	}
	return isTTY
}

func stdoutIsTTY() bool {
	fi, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

func openBrowser(url string) {
	var cmd string
	var args []string
	switch runtime.GOOS {
	case "darwin":
		cmd, args = "open", []string{url}
	case "windows":
		cmd, args = "rundll32", []string{"url.dll,FileProtocolHandler", url}
	default:
		cmd, args = "xdg-open", []string{url}
	}
	_ = exec.Command(cmd, args...).Start()
}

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
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/4ltena/projstat/internal/config"
	"github.com/4ltena/projstat/internal/paths"
	"github.com/4ltena/projstat/internal/server"
	"github.com/4ltena/projstat/internal/term"
	"github.com/4ltena/projstat/internal/transcript"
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
		case "classify":
			os.Exit(runClassify(os.Args[2:], os.Stdout, os.Stderr))
		case "health":
			os.Exit(runHealth(os.Args[2:], os.Stdout, os.Stderr))
		case "audit":
			os.Exit(runAudit(os.Args[2:], os.Stdout, os.Stderr))
		case "tui":
			os.Exit(runTUI(os.Args[2:], os.Stdout, os.Stderr))
		}
	}

	var (
		showVersion bool
		rootFlag    string
		noBrowser   bool
		noTerminal  bool
	)
	flag.BoolVar(&showVersion, "version", false, "print version and exit")
	flag.BoolVar(&showVersion, "v", false, "print version and exit (shorthand)")
	flag.StringVar(&rootFlag, "root", "", "projects root directory to scan (overrides PROJSTAT_ROOT)")
	flag.BoolVar(&noBrowser, "no-browser", false, "do not open the dashboard in a browser")
	flag.BoolVar(&noTerminal, "no-terminal", false, "disable the embedded terminal")
	flag.Parse()

	if showVersion {
		fmt.Println(versionString())
		return
	}

	root := mustResolveRoot(rootFlag)
	tomlPath := filepath.Join(root, "projects.toml")
	cfg, auditReport, err := config.Inspect(tomlPath, root)
	logConfigWarnings(auditReport)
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

	// The terminal layer is the only part of projstat that starts a process.
	// It is guarded by a token; without a state home there is nowhere to keep
	// one, so the feature turns itself off rather than running unauthenticated.
	var terms *term.Manager
	token := ""
	tcfg := cfg.Settings.Terminal
	if shouldEnableTerminal(noTerminal, tcfg, term.NewManager(term.Options{}).Supported()) {
		if home, err := paths.StateHome(); err != nil {
			log.Printf("projstat: no state directory (%v); the terminal is disabled", err)
		} else if tok, err := server.LoadOrCreateToken(paths.TokenPath(home)); err != nil {
			log.Printf("projstat: cannot create the API token (%v); the terminal is disabled", err)
		} else {
			token = tok
			terms = term.NewManager(term.Options{
				Max:         tcfg.Max,
				IdleTimeout: time.Duration(tcfg.IdleMinutes) * time.Minute,
			})
		}
	}

	meta := server.Meta{Version: version, Commit: commit, Date: date}
	claudeHome, codexHome := transcript.DefaultHomes()
	index := transcript.New(claudeHome, codexHome)
	// Prime before serving so the first card click can list sessions. Start
	// keeps the index fresh on its independent five-second ticker.
	index.Refresh(root, cfg.Projects)
	srv := server.New(root, web.Static, cfg, meta, server.Options{
		EventsDir:    eventsDir,
		Retention:    retention,
		SettingsPath: defaultSettingsPath(),
		Terms:        terms,
		Token:        token,
		Port:         cfg.Settings.Port,
		Index:        index,
	})

	url := "http://" + addr

	// The token authenticates the terminal API, which spawns shells. It rides in
	// the URL exactly once, on the tab projstat opens itself — app.js moves it to
	// sessionStorage and scrubs the address bar. It must NOT reach the printed
	// status line: stdout lands in terminal scrollback and, under a process
	// manager, in a log file, and anyone who reads it could drive the shell. So
	// the token goes only to openBrowser (a program), never to the human line.
	openURL := url
	if token != "" {
		openURL += "/?t=" + token
	}

	// SIGINT/SIGTERM must reach the terminal layer. A projstat that exits while
	// its children keep running leaves orphaned shells the user finds weeks
	// later in ps — and an orphaned `claude` still burns tokens.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go srv.Start(ctx)

	if shouldOpenBrowser(noBrowser, os.Getenv("CI"), stdoutIsTTY()) {
		go func() {
			time.Sleep(300 * time.Millisecond)
			openBrowser(openURL)
		}()
	}
	fmt.Printf("projstat: %d projects configured. serving %s\n", len(cfg.Projects), url)

	// No WriteTimeout: /api/stream is a long-lived SSE connection and any
	// WriteTimeout would sever it. ReadHeaderTimeout is the one we want.
	httpSrv := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- httpSrv.Serve(ln) }()

	var serveErr error
	select {
	case serveErr = <-errc:
	case <-ctx.Done():
	}

	shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutCtx)
	if terms != nil {
		terms.CloseAll()
	}
	if serveErr != nil && serveErr != http.ErrServerClosed {
		log.Fatalf("projstat: HTTP server stopped: %v", serveErr)
	}
	fmt.Println("projstat: stopped")
}

func logConfigWarnings(report config.AuditReport) {
	for _, warning := range report.Warnings {
		log.Printf("projstat: project discovery warning: %s", warning)
	}
	for _, item := range report.Items {
		for _, warning := range item.Warnings {
			log.Printf("projstat: project discovery warning: %s", warning)
		}
	}
}

// shouldEnableTerminal applies precedence -no-terminal > config > platform.
func shouldEnableTerminal(flagNoTerm bool, cfg config.TerminalConfig, supported bool) bool {
	if flagNoTerm || !cfg.Enabled {
		return false
	}
	return supported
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

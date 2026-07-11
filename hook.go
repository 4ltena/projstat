package main

import (
	"flag"
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/4ltena/projstat/internal/config"
	"github.com/4ltena/projstat/internal/desktopnotify"
	"github.com/4ltena/projstat/internal/event"
	"github.com/4ltena/projstat/internal/eventstore"
	"github.com/4ltena/projstat/internal/hookcmd"
	"github.com/4ltena/projstat/internal/paths"
)

// maxEventName bounds the event name we are willing to record.
//
// event.MarshalLine shrinks oversize records field by field, but Ev is not one
// of the shrinkable fields: a name longer than event.MaxLineBytes makes it loop
// forever. The payload's hook_event_name is attacker- and bug-reachable (stdin
// is accepted up to 1 MiB), so it is bounded here rather than trusted. A hang
// would be worse than a non-zero exit: Claude Code would wait on us forever.
const maxEventName = 64

// runHook handles one hook invocation. It ALWAYS returns 0.
//
// A non-zero exit from a hook is a control signal: exit 2 on Stop prevents
// Claude from stopping and forces the conversation onward; on UserPromptSubmit
// it erases the user's prompt. Nothing this command can fail at is worth doing
// that to the user, so every error path is swallowed to stderr.
//
// Nothing is ever written to stdout. On exit 0 Claude Code parses a hook's
// stdout as JSON control output, and for SessionStart and UserPromptSubmit it
// injects that text straight into the model's context.
func runHook(args []string, stdin io.Reader, stderr io.Writer) (code int) {
	defer func() {
		if r := recover(); r != nil {
			// An uncaught panic exits 2, which is exactly the control signal we
			// must never send. Absorb it.
			fmt.Fprintf(stderr, "projstat hook: recovered: %v\n", r)
			code = 0
		}
	}()

	fs := flag.NewFlagSet("hook", flag.ContinueOnError)
	fs.SetOutput(stderr) // never stdout
	var evName, mtype string
	var noNotify bool
	fs.StringVar(&evName, "event", "", "hook event name")
	fs.StringVar(&mtype, "mtype", "", "notification matcher type")
	fs.BoolVar(&noNotify, "no-notify", false, "record the event but do not notify")
	if err := fs.Parse(args); err != nil {
		fmt.Fprintf(stderr, "projstat hook: %v\n", err)
		return 0
	}

	p, err := hookcmd.Parse(stdin)
	if err != nil {
		fmt.Fprintf(stderr, "projstat hook: parse: %v\n", err)
		return 0
	}
	if evName == "" {
		evName = p.HookEventName
	}
	if evName == "" {
		fmt.Fprintln(stderr, "projstat hook: no event name")
		return 0
	}
	if len(evName) > maxEventName {
		fmt.Fprintln(stderr, "projstat hook: event name too long")
		return 0
	}

	now := time.Now().Unix()
	e, ok := hookcmd.ToEvent(p, evName, mtype, now, gitBranch(p.CWD))
	if !ok {
		return 0
	}

	home, err := paths.StateHome()
	if err != nil {
		fmt.Fprintf(stderr, "projstat hook: state home: %v\n", err)
		return 0
	}
	dir := paths.EventsDir(home)

	turnSeconds := 0
	if evName == event.EvStop {
		turnSeconds = turnLength(dir, e)
	}

	if err := eventstore.Append(dir, e); err != nil {
		fmt.Fprintf(stderr, "projstat hook: append: %v\n", err)
		// 通知は続ける。記録に失敗しても、人間に知らせる価値は残る。
	}

	if noNotify {
		return 0
	}
	cfg := config.LoadNotify(paths.ConfigPath(home))
	if !cfg.ShouldNotify(evName, p.Reason, turnSeconds, projectLabel(p.CWD)) {
		return 0
	}
	n := desktopnotify.New(runtime.GOOS, cfg.NotifyCmd)
	if err := n.Notify(buildNotification(evName, mtype, p, e, turnSeconds, cfg.Sound)); err != nil {
		fmt.Fprintf(stderr, "projstat hook: notify: %v\n", err)
	}
	return 0
}

// turnLength finds the UserPromptSubmit that opened this turn and returns how
// long the user waited. Zero when the opening event is not on disk.
func turnLength(dir string, e event.Event) int {
	if e.PID == "" {
		return 0
	}
	evs, _, err := eventstore.ReadAll(dir)
	if err != nil {
		return 0
	}
	for i := len(evs) - 1; i >= 0; i-- {
		if evs[i].Ev == event.EvUserPromptSubmit && evs[i].PID == e.PID {
			if d := e.TS - evs[i].TS; d > 0 {
				return int(d)
			}
			return 0
		}
	}
	return 0
}

// projectLabel is the display key used for muting and for the banner title. The
// hook does not know the scan root, so it uses the last two path segments,
// which is what the server's category/name split produces for a rooted project.
func projectLabel(cwd string) string {
	parts := strings.Split(strings.TrimSuffix(cwd, "/"), "/")
	if len(parts) >= 2 {
		return parts[len(parts)-2] + "/" + parts[len(parts)-1]
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return cwd
}

// gitBranch reads the current branch without paying for a git process when the
// directory is not a repository.
func gitBranch(dir string) string {
	cmd := exec.Command("git", "-C", dir, "rev-parse", "--abbrev-ref", "HEAD")
	cmd.Env = append(cmd.Environ(), "GIT_OPTIONAL_LOCKS=0")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// buildNotification composes the banner. The assistant's message is read from
// memory and shown, but never persisted.
func buildNotification(evName, mtype string, p hookcmd.Payload, e event.Event, turnSeconds int, sound string) desktopnotify.Notification {
	title := projectLabel(p.CWD)
	if e.Br != "" {
		title += " @" + e.Br
	}
	var body string
	switch evName {
	case event.EvStop:
		body = "応答完了"
		if turnSeconds > 0 {
			body += "（" + humanDuration(turnSeconds) + "）"
		}
		if m := firstLine(p.LastAssistantMessage, 120); m != "" {
			body += " " + m
		}
	case event.EvNotification:
		body = notificationBody(mtype)
		if m := firstLine(p.Message, 120); m != "" {
			body += " " + m
		}
	case event.EvStopFailure:
		body = "API エラーで中断"
		if p.Reason != "" {
			body += "（" + p.Reason + "）"
		}
	case event.EvSessionEnd:
		body = "セッション終了"
		if p.Reason != "" {
			body += "（" + p.Reason + "）"
		}
	default:
		body = evName
	}
	return desktopnotify.Notification{Title: title, Body: body, Sound: sound}
}

func notificationBody(mtype string) string {
	switch mtype {
	case "permission_prompt":
		return "許可待ち"
	case "idle_prompt":
		return "入力待ち"
	case "agent_needs_input":
		return "エージェントが入力を待っています"
	case "elicitation_dialog":
		return "確認待ち"
	}
	return "通知"
}

func humanDuration(sec int) string {
	if sec < 60 {
		return fmt.Sprintf("%d秒", sec)
	}
	m := sec / 60
	s := sec % 60
	if m < 60 {
		if s == 0 {
			return fmt.Sprintf("%d分", m)
		}
		return fmt.Sprintf("%d分%d秒", m, s)
	}
	return fmt.Sprintf("%d時間%d分", m/60, m%60)
}

func firstLine(s string, n int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

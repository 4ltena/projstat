// Package desktopnotify fires a desktop notification from the hook process.
//
// The hook, not the server, notifies. The dashboard is usually not running
// while Claude Code is, so routing notifications through the server would mean
// they simply never appear.
package desktopnotify

import (
	"os"
	"os/exec"
	"strings"
)

// Notification is what the user sees.
type Notification struct {
	Title string
	Body  string
	Sound string // macOS only; empty means silent
}

// Notifier fires a notification. Failures are reported but never fatal.
type Notifier interface {
	Notify(Notification) error
}

// Command builds the argv for goos. notifyCmd, when non-empty, overrides the
// per-OS default and is run through sh -c; that is the escape hatch for ntfy,
// Slack, and the like.
//
// The notification text is NOT substituted into notifyCmd. It reaches the
// command through the environment (see Env), and the user's script reads
// $PROJSTAT_TITLE and $PROJSTAT_BODY. Interpolating it into the command string
// would be a command-injection hole with the assistant's own output as the
// payload: Body carries a line of Claude's reply, and any text that escaped the
// user's quoting would run as a shell command in the hook.
//
// ok is false when the OS has no supported notifier. That is not an error: the
// caller carries on without notifying.
func Command(goos string, n Notification, notifyCmd string) (string, []string, bool) {
	if notifyCmd != "" {
		return "sh", []string{"-c", notifyCmd}, true
	}
	switch goos {
	case "darwin":
		script := "display notification \"" + escapeAppleScript(n.Body) + "\"" +
			" with title \"" + escapeAppleScript(n.Title) + "\""
		if n.Sound != "" {
			script += " sound name \"" + escapeAppleScript(n.Sound) + "\""
		}
		return "osascript", []string{"-e", script}, true
	case "linux":
		return "notify-send", []string{"--app-name=projstat", n.Title, n.Body}, true
	case "windows":
		// Windows 10+ ships the toast API; no extra PowerShell module needed.
		ps := `[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType=WindowsRuntime] > $null;` +
			`$t=[Windows.UI.Notifications.ToastNotificationManager]::GetTemplateContent(1);` +
			`$n=$t.GetElementsByTagName('text');` +
			`$n.Item(0).AppendChild($t.CreateTextNode('` + escapePowerShell(n.Title) + `')) > $null;` +
			`$n.Item(1).AppendChild($t.CreateTextNode('` + escapePowerShell(n.Body) + `')) > $null;` +
			`[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier('projstat').Show(` +
			`[Windows.UI.Notifications.ToastNotification]::new($t))`
		return "powershell", []string{"-NoProfile", "-NonInteractive", "-Command", ps}, true
	}
	return "", nil, false
}

// escapeAppleScript escapes a Go string for an AppleScript string literal.
// Backslash must be escaped before the quote, or the quote's own escape gets
// double-escaped.
func escapeAppleScript(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return strings.ReplaceAll(s, "\n", " ")
}

// escapePowerShell escapes a Go string for a single-quoted PowerShell literal.
func escapePowerShell(s string) string {
	s = strings.ReplaceAll(s, "'", "''")
	return strings.ReplaceAll(s, "\n", " ")
}

// Env is how the notification text reaches a custom notify_cmd. Passing it in
// the environment rather than the command string means the shell never re-parses
// our data, so no quoting mistake can turn Claude's reply into a command.
func Env(n Notification) []string {
	return []string{
		"PROJSTAT_TITLE=" + n.Title,
		"PROJSTAT_BODY=" + n.Body,
		"PROJSTAT_SOUND=" + n.Sound,
	}
}

type execNotifier struct {
	goos      string
	notifyCmd string
}

// New returns a Notifier that shells out to the platform's notifier.
func New(goos, notifyCmd string) Notifier { return execNotifier{goos: goos, notifyCmd: notifyCmd} }

func (e execNotifier) Notify(n Notification) error {
	name, args, ok := Command(e.goos, n, e.notifyCmd)
	if !ok {
		return nil
	}
	cmd := exec.Command(name, args...)
	cmd.Env = append(os.Environ(), Env(n)...)
	return cmd.Run()
}

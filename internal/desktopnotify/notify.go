// Package desktopnotify fires a desktop notification from the hook process.
//
// The hook, not the server, notifies. The dashboard is usually not running
// while Claude Code is, so routing notifications through the server would mean
// they simply never appear.
package desktopnotify

import (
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
// per-OS default and is run through sh -c with {title} and {body} substituted;
// that is the escape hatch for ntfy, Slack, and the like.
//
// ok is false when the OS has no supported notifier. That is not an error: the
// caller carries on without notifying.
func Command(goos string, n Notification, notifyCmd string) (string, []string, bool) {
	if notifyCmd != "" {
		s := strings.ReplaceAll(notifyCmd, "{title}", n.Title)
		s = strings.ReplaceAll(s, "{body}", n.Body)
		return "sh", []string{"-c", s}, true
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
	return exec.Command(name, args...).Run()
}

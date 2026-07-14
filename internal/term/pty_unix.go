//go:build !windows

package term

import (
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/creack/pty"
)

const ptySupported = true

// startPTY starts argv in dir behind a pty. pty.Start puts the child in its own
// session and makes the pty its controlling terminal, so the child's pid is
// also its process-group id — which is what lets killGroup reach the
// grandchildren.
func startPTY(argv []string, dir string, cols, rows uint16) (*os.File, *exec.Cmd, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TERM=xterm-256color", "PROJSTAT_TERM=1")

	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: cols, Rows: rows})
	if err != nil {
		return nil, nil, err
	}
	return f, cmd, nil
}

func resizePTY(f *os.File, cols, rows uint16) error {
	return pty.Setsize(f, &pty.Winsize{Cols: cols, Rows: rows})
}

// killGroup sends sig to the child's whole process group. Signalling the pid
// alone leaves the grandchildren — a `claude` that spawned a test run keeps
// running with no terminal attached, forever.
func killGroup(pid int, sig syscall.Signal) {
	if pid <= 0 {
		return
	}
	_ = syscall.Kill(-pid, sig)
}

// terminate escalates: SIGHUP is what a closing terminal sends, and well-behaved
// programs save and exit on it. SIGKILL is the backstop.
func terminate(pid int, grace time.Duration, done <-chan struct{}) {
	killGroup(pid, syscall.SIGHUP)
	select {
	case <-done:
		return
	case <-time.After(grace):
		killGroup(pid, syscall.SIGKILL)
	}
}

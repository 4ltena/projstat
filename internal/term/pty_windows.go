//go:build windows

package term

import (
	"os"
	"os/exec"
	"syscall"
	"time"
)

// creack/pty has no Windows implementation. The board still builds and runs on
// Windows; the terminal pane reports that it is unavailable and shows the
// command to run by hand.
const ptySupported = false

func startPTY(argv []string, dir string, cols, rows uint16) (*os.File, *exec.Cmd, error) {
	return nil, nil, ErrUnsupported
}

func resizePTY(f *os.File, cols, rows uint16) error { return ErrUnsupported }

func killGroup(pid int, sig syscall.Signal) {}

func terminate(pid int, grace time.Duration, done <-chan struct{}) {}

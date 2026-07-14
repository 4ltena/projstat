//go:build !windows

package term

import (
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func newTestManager(t *testing.T, max int) *Manager {
	t.Helper()
	m := NewManager(Options{Max: max, IdleTimeout: time.Hour, Scrollback: 4096})
	t.Cleanup(m.CloseAll)
	return m
}

func TestOpenRunsInTheProjectDirectory(t *testing.T) {
	dir := t.TempDir()
	m := newTestManager(t, 4)

	tm, err := m.Open(Spec{Project: "p", Dir: dir, Engine: EngineShell})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	_, ch, cancel := tm.Subscribe()
	defer cancel()

	if _, err := tm.Write([]byte("pwd\n")); err != nil {
		t.Fatalf("Write: %v", err)
	}

	got := readUntil(t, ch, dir, 5*time.Second)
	if !strings.Contains(got, dir) {
		t.Errorf("pwd did not print %q; got:\n%s", dir, got)
	}
}

func readUntil(t *testing.T, ch <-chan []byte, want string, d time.Duration) string {
	t.Helper()
	deadline := time.After(d)
	var sb strings.Builder
	for {
		select {
		case b, ok := <-ch:
			if !ok {
				return sb.String()
			}
			sb.Write(b)
			if strings.Contains(sb.String(), want) {
				return sb.String()
			}
		case <-deadline:
			return sb.String()
		}
	}
}

func TestSubscribeReplaysTheBacklog(t *testing.T) {
	m := newTestManager(t, 4)
	tm, err := m.Open(Spec{Project: "p", Dir: t.TempDir(), Engine: EngineShell})
	if err != nil {
		t.Fatal(err)
	}
	_, ch, cancel := tm.Subscribe()
	tm.Write([]byte("echo MARKER_ONE\n"))
	readUntil(t, ch, "MARKER_ONE", 5*time.Second)
	cancel()

	// 再アタッチ: 直前の出力が backlog として返ること
	backlog, _, cancel2 := tm.Subscribe()
	defer cancel2()
	if !strings.Contains(string(backlog), "MARKER_ONE") {
		t.Errorf("backlog does not replay earlier output; got:\n%s", backlog)
	}
}

func TestOpenEnforcesTheLimit(t *testing.T) {
	m := newTestManager(t, 1)
	if _, err := m.Open(Spec{Project: "p", Dir: t.TempDir(), Engine: EngineShell}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Open(Spec{Project: "q", Dir: t.TempDir(), Engine: EngineShell}); err != ErrTooMany {
		t.Errorf("err = %v, want ErrTooMany — an old terminal must never be killed to make room", err)
	}
}

// TestOpenEnforcesTheLimitUnderConcurrency pins the limit against a
// check-then-act race: the count must be reserved while the pty is being
// started, not re-read afterwards.
func TestOpenEnforcesTheLimitUnderConcurrency(t *testing.T) {
	const max = 2
	m := newTestManager(t, max)

	var wg sync.WaitGroup
	var opened atomic.Int64
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := m.Open(Spec{Project: "p", Dir: t.TempDir(), Engine: EngineShell}); err == nil {
				opened.Add(1)
			} else if err != ErrTooMany {
				t.Errorf("Open: err = %v, want ErrTooMany", err)
			}
		}()
	}
	wg.Wait()

	if got := opened.Load(); got != max {
		t.Errorf("opened %d terminals, want %d", got, max)
	}
	if got := len(m.List()); got != max {
		t.Errorf("List has %d terminals, want %d", got, max)
	}
}

// TestSubscribeAfterExitReturnsAClosedChannel: a subscriber that attaches after
// the child is gone must still see the stream end, or the websocket bridge in
// Task 8 waits on a channel nobody will ever close.
func TestSubscribeAfterExitReturnsAClosedChannel(t *testing.T) {
	m := newTestManager(t, 4)
	tm, err := m.Open(Spec{Project: "p", Dir: t.TempDir(), Engine: EngineShell})
	if err != nil {
		t.Fatal(err)
	}
	tm.Write([]byte("exit 0\n"))
	select {
	case <-tm.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("Done() never fired")
	}

	_, ch, cancel := tm.Subscribe()
	defer cancel()
	select {
	case _, ok := <-ch:
		if ok {
			t.Errorf("channel delivered a frame after the child exited")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Subscribe after exit returned a channel that is never closed")
	}
}

func TestCloseAllLeavesNoChildProcess(t *testing.T) {
	m := NewManager(Options{Max: 4, IdleTimeout: time.Hour, Scrollback: 4096})
	tm, err := m.Open(Spec{Project: "p", Dir: t.TempDir(), Engine: EngineShell})
	if err != nil {
		t.Fatal(err)
	}
	pid := tm.pid()
	if pid <= 0 {
		t.Fatal("no pid")
	}
	// 子（シェルの下の孫）も含めて死ぬことを見るため、長寿命のプロセスを走らせる
	tm.Write([]byte("sleep 300 &\nsleep 300\n"))
	time.Sleep(500 * time.Millisecond)

	m.CloseAll()

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if !alive(pid) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("pid %d is still alive after CloseAll: the server leaked a shell", pid)
}

// alive reports whether pid still exists. signal 0 does not deliver anything;
// it only performs the permission and existence check.
func alive(pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return p.Signal(syscall.Signal(0)) == nil
}

func TestDoneFiresWhenTheChildExits(t *testing.T) {
	m := newTestManager(t, 4)
	tm, err := m.Open(Spec{Project: "p", Dir: t.TempDir(), Engine: EngineShell})
	if err != nil {
		t.Fatal(err)
	}
	tm.Write([]byte("exit 3\n"))
	select {
	case <-tm.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("Done() never fired")
	}
	if got := tm.ExitCode(); got != 3 {
		t.Errorf("ExitCode = %d, want 3", got)
	}
}

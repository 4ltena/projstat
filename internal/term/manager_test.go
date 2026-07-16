//go:build !windows

package term

import (
	"os"
	"path/filepath"
	"strconv"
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

func TestOpenReusesAnIdenticalTerminalUnderConcurrency(t *testing.T) {
	m := newTestManager(t, 2)
	spec := Spec{Project: "p", Dir: t.TempDir(), Engine: EngineShell}

	const callers = 8
	ids := make(chan string, callers)
	errCh := make(chan error, callers)
	var wg sync.WaitGroup
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tm, err := m.Open(spec)
			if err != nil {
				errCh <- err
				return
			}
			ids <- tm.ID()
		}()
	}
	wg.Wait()
	close(ids)
	close(errCh)

	for err := range errCh {
		t.Errorf("Open: %v", err)
	}
	first := ""
	for id := range ids {
		if first == "" {
			first = id
		} else if id != first {
			t.Errorf("id = %q, want reused %q", id, first)
		}
	}
	if got := len(m.List()); got != 1 {
		t.Fatalf("List has %d terminals, want 1", got)
	}
}

func TestOpenDoesNotReuseATerminalThatIsClosing(t *testing.T) {
	m := newTestManager(t, 2)
	spec := Spec{Project: "p", Dir: t.TempDir(), Engine: EngineShell}

	first, err := m.Open(spec)
	if err != nil {
		t.Fatal(err)
	}
	first.close()

	second, err := m.Open(spec)
	if err != nil {
		t.Fatal(err)
	}
	if second.ID() == first.ID() {
		t.Fatal("Open reused a terminal after its shutdown had started")
	}
}

func TestCleanupLeaseClosesOnlyAnUnclaimedTerminal(t *testing.T) {
	m := newTestManager(t, 2)
	tm, created, lease, err := m.OpenOrGet(Spec{
		Project: "p", Dir: t.TempDir(), Engine: EngineShell,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !created || lease == "" {
		t.Fatalf("created = %v, lease = %q", created, lease)
	}
	result, err := m.CloseIfLease(tm.ID(), lease)
	if err != nil {
		t.Fatal(err)
	}
	if result != LeaseClosed {
		t.Fatalf("release result = %v, want LeaseClosed", result)
	}
	if _, ok := m.Get(tm.ID()); ok {
		t.Fatal("conditionally closed terminal remains registered")
	}
}

func TestCleanupLeaseAndClaimAreAtomic(t *testing.T) {
	m := newTestManager(t, 2)
	tm, _, lease, err := m.OpenOrGet(Spec{
		Project: "p", Dir: t.TempDir(), Engine: EngineShell,
	})
	if err != nil {
		t.Fatal(err)
	}

	start := make(chan struct{})
	var claimed bool
	var result CloseLeaseResult
	var closeErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		_, claimed = m.Claim(tm.ID())
	}()
	go func() {
		defer wg.Done()
		<-start
		result, closeErr = m.CloseIfLease(tm.ID(), lease)
	}()
	close(start)
	wg.Wait()

	if closeErr != nil && closeErr != os.ErrNotExist {
		t.Fatal(closeErr)
	}
	closed := result == LeaseClosed
	if claimed == closed {
		t.Fatalf("claimed = %v, result = %v; exactly one operation must win", claimed, result)
	}
}

func TestCleanupLeaseWaitsForAllOutstandingRequests(t *testing.T) {
	m := newTestManager(t, 2)
	spec := Spec{Project: "p", Dir: t.TempDir(), Engine: EngineShell}
	first, _, lease, err := m.OpenOrGet(spec)
	if err != nil {
		t.Fatal(err)
	}
	second, created, secondLease, err := m.OpenOrGet(spec)
	if err != nil {
		t.Fatal(err)
	}
	if created || secondLease == "" || secondLease == lease || second.ID() != first.ID() {
		t.Fatalf("reuse = (%q, %v, %q), first = %q", second.ID(), created, secondLease, first.ID())
	}
	result, err := m.CloseIfLease(first.ID(), secondLease)
	if err != nil {
		t.Fatal(err)
	}
	if result != LeaseReleased {
		t.Fatalf("first stale release = %v, want LeaseReleased", result)
	}
	if _, ok := m.Get(first.ID()); !ok {
		t.Fatal("one stale caller closed a terminal with another outstanding caller")
	}
	result, err = m.CloseIfLease(first.ID(), lease)
	if err != nil {
		t.Fatal(err)
	}
	if result != LeaseClosed {
		t.Fatalf("final stale release = %v, want LeaseClosed", result)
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

// TestTerminateReapsGrandchildrenOfAnExecdProcess exercises the topology the
// shipping engines actually run: `sh -lc 'exec claude …'`, where the exec
// replaces the login shell so there is no interactive shell left to forward
// signals to its jobs. A grandchild forked below the exec'd process must not
// survive teardown.
//
// Note on what this does and does not prove. It asserts the grandchild dies; it
// does NOT isolate killGroup's process-group targeting as the cause, because
// teardown also closes the pty master, and closing it makes the kernel SIGHUP
// the pty's foreground process group — which, for a non-interactive shell whose
// background jobs share its group, already includes the grandchild. Both paths
// reap it, so the test passes even under pid-only signalling. It is a regression
// guard on the end-to-end result (grandchildren of an exec'd process are gone
// after teardown), not a discriminator of the mechanism. killGroup's group
// targeting remains load-bearing for engines whose children set their own
// process group, where the pty-close path would not reach them.
func TestTerminateReapsGrandchildrenOfAnExecdProcess(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "grandchild.pid")

	// `exec sh -c '…'` replaces the top process, matching the shipping engines'
	// `sh -lc 'exec claude …'`. The inner sh forks a grandchild that records its
	// own pid and sleeps long. Drive startPTY/terminate directly — the point is
	// the process topology, not an Engine, and Open only takes an Engine.
	argv := []string{
		Shell(), "-lc",
		`exec sh -c 'sh -c "echo \$\$ > ` + marker + `; exec sleep 300" & sleep 300'`,
	}
	f, cmd, err := startPTY(argv, dir, 80, 24)
	if err != nil {
		t.Fatalf("startPTY: %v", err)
	}
	done := make(chan struct{})
	go func() { _, _ = cmd.Process.Wait(); close(done) }()

	grandPID := 0
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(marker); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && pid > 0 {
				grandPID = pid
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if grandPID == 0 {
		_ = f.Close()
		terminate(cmd.Process.Pid, 200*time.Millisecond, done)
		t.Fatal("grandchild never recorded its pid")
	}

	// Exactly what CloseAll does to each term: SIGHUP the group, then SIGKILL.
	terminate(cmd.Process.Pid, 200*time.Millisecond, done)
	_ = f.Close()

	deadline = time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if !alive(grandPID) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	_ = syscall.Kill(grandPID, syscall.SIGKILL) // clean up the leak the test just proved
	t.Fatalf("grandchild %d survived terminate: it signalled the pid, not the group", grandPID)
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

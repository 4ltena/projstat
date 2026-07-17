package term

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"
)

var ErrTooMany = errors.New("term: too many open terminals")
var ErrUnsupported = errors.New("term: not supported on this platform")

// Options bounds what the terminal layer may consume. Every number here exists
// to keep a long-running board from leaking processes or memory.
type Options struct {
	Max         int           // concurrent terminals; 0 -> 8
	IdleTimeout time.Duration // no subscriber and no output for this long -> reap; 0 -> 60m
	Scrollback  int           // bytes replayed on re-attach; 0 -> 64 KiB
	Grace       time.Duration // SIGHUP -> SIGKILL delay; 0 -> 5s
}

func (o Options) withDefaults() Options {
	if o.Max <= 0 {
		o.Max = 8
	}
	if o.IdleTimeout <= 0 {
		o.IdleTimeout = 60 * time.Minute
	}
	if o.Scrollback <= 0 {
		o.Scrollback = 64 << 10
	}
	if o.Grace <= 0 {
		o.Grace = 5 * time.Second
	}
	return o
}

// Spec describes a terminal to open. Dir is resolved by the server from the
// project key; it never arrives from the browser.
type Spec struct {
	Project   string
	Dir       string
	Engine    Engine
	SessionID string
	BatchID   string
}

// Info is the public view of a live terminal.
type Info struct {
	ID        string    `json:"id"`
	Project   string    `json:"project"`
	Engine    Engine    `json:"engine"`
	SessionID string    `json:"sessionId"`
	BatchID   string    `json:"batchId,omitempty"`
	StartedAt time.Time `json:"startedAt"`
	Attached  int       `json:"attached"`
}

type Manager struct {
	opts Options

	mu      sync.Mutex
	terms   map[string]*Term
	batches map[string]*batch
}

func NewManager(opts Options) *Manager {
	return &Manager{
		opts:    opts.withDefaults(),
		terms:   map[string]*Term{},
		batches: map[string]*batch{},
	}
}

// Supported reports whether this platform can open a PTY at all.
func (m *Manager) Supported() bool { return ptySupported }

func (m *Manager) Open(spec Spec) (*Term, error) {
	t, _, _, err := m.OpenOrGet(spec)
	if err == nil {
		t.markClaimed()
	}
	return t, err
}

// OpenOrGet atomically returns an existing live terminal for the same spec or
// starts one. Serializing the short fork/register section prevents two browser
// tabs from racing identical requests into duplicate agents. The bool reports
// whether this call created the terminal. Every POST for an unclaimed terminal
// gets its own cleanup lease. A stale caller releases only its lease; the PTY is
// reclaimed after all callers are stale. Attachment revokes the whole set.
func (m *Manager) OpenOrGet(spec Spec) (*Term, bool, string, error) {
	if !ptySupported {
		return nil, false, "", ErrUnsupported
	}
	argv, err := BuildArgv(Shell(), spec.Engine, spec.SessionID)
	if err != nil {
		return nil, false, "", err
	}

	m.mu.Lock()
	for _, existing := range m.terms {
		if existing.spec != spec {
			continue
		}
		cleanupLease, reusable := existing.addCleanupLease()
		if reusable {
			m.mu.Unlock()
			return existing, false, cleanupLease, nil
		}
	}
	if len(m.terms) >= m.opts.Max {
		m.mu.Unlock()
		// Reject rather than evict. Killing someone's running agent to make room
		// for a click is not a trade the user agreed to.
		return nil, false, "", ErrTooMany
	}

	f, cmd, err := startPTY(argv, spec.Dir, 120, 40)
	if err != nil {
		m.mu.Unlock()
		return nil, false, "", err
	}

	cleanupLease := newID()
	t := m.newTerm(spec, f, cmd, map[string]struct{}{cleanupLease: {}})

	// Register before releasing the serialization lock and before the goroutines
	// start. A concurrent identical Open now finds this exact terminal.
	m.terms[t.id] = t
	m.mu.Unlock()

	go t.pump()
	go t.wait(func() { m.drop(t.id) })
	return t, true, cleanupLease, nil
}

func (m *Manager) Get(id string) (*Term, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.terms[id]
	return t, ok
}

// Claim returns a terminal for a WebSocket attachment and atomically revokes
// its cleanup lease. If stale cleanup won the race first, Claim fails
// instead of attaching to a terminal that is already shutting down.
func (m *Manager) Claim(id string) (*Term, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.terms[id]
	if !ok || !t.markClaimed() {
		return nil, false
	}
	return t, true
}

func (m *Manager) List() []Info {
	m.mu.Lock()
	ts := make([]*Term, 0, len(m.terms))
	for _, t := range m.terms {
		ts = append(ts, t)
	}
	m.mu.Unlock()

	// info() can spend time copying term state, so keep it outside the manager's
	// lock. Lifecycle operations that need both locks always take manager -> term.
	out := make([]Info, 0, len(ts))
	for _, t := range ts {
		out = append(out, t.info())
	}
	return out
}

// Capacity returns the current number of registered terminals and the hard
// limit shared by individual and batch terminals.
func (m *Manager) Capacity() (used, limit int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.terms), m.opts.Max
}

func (m *Manager) Close(id string) error {
	m.mu.Lock()
	t, ok := m.terms[id]
	m.mu.Unlock()
	if !ok {
		return os.ErrNotExist
	}
	t.close()
	return nil
}

type CloseLeaseResult uint8

const (
	LeaseMismatch CloseLeaseResult = iota
	LeaseReleased
	LeaseClosed
)

// CloseIfLease releases one stale caller's lease. It closes the terminal only
// after every outstanding caller is stale; attachment revokes all leases. The
// map entry is removed before termination so a replacement does not hit Max.
func (m *Manager) CloseIfLease(id, lease string) (CloseLeaseResult, error) {
	m.mu.Lock()
	t, ok := m.terms[id]
	if !ok {
		m.mu.Unlock()
		return LeaseMismatch, os.ErrNotExist
	}
	pid, result := t.releaseCleanupLease(lease)
	if result == LeaseClosed {
		delete(m.terms, id)
	}
	m.mu.Unlock()
	if result != LeaseClosed {
		return result, nil
	}
	terminate(pid, t.grace, t.done)
	return LeaseClosed, nil
}

// CloseAll terminates every terminal and waits for the children to die. The
// server calls it on SIGINT/SIGTERM: a projstat that exits leaving orphaned
// shells is a bug the user discovers weeks later in `ps`.
func (m *Manager) CloseAll() {
	m.mu.Lock()
	ts := make([]*Term, 0, len(m.terms))
	for _, t := range m.terms {
		ts = append(ts, t)
	}
	m.mu.Unlock()

	var wg sync.WaitGroup
	for _, t := range ts {
		wg.Add(1)
		go func(t *Term) {
			defer wg.Done()
			t.close()
			<-t.done
		}(t)
	}
	wg.Wait()
}

// Reap closes the terminals with no subscriber and no output for IdleTimeout.
// Called from the server's ticker.
func (m *Manager) Reap(now time.Time) {
	m.mu.Lock()
	ts := make([]*Term, 0, len(m.terms))
	for _, t := range m.terms {
		ts = append(ts, t)
	}
	m.mu.Unlock()

	for _, t := range ts {
		if t.idleSince(now) > m.opts.IdleTimeout {
			t.close()
		}
	}
}

func (m *Manager) drop(id string) {
	m.mu.Lock()
	t := m.terms[id]
	delete(m.terms, id)
	if t != nil && t.spec.BatchID != "" {
		if b := m.batches[t.spec.BatchID]; b != nil {
			b.markExited(id)
			if b.allExited() {
				delete(m.batches, b.id)
			}
		}
	}
	m.mu.Unlock()
}

func (m *Manager) newTerm(spec Spec, f *os.File, cmd *exec.Cmd, leases map[string]struct{}) *Term {
	now := time.Now()
	return &Term{
		id:            newID(),
		spec:          spec,
		pty:           f,
		cmd:           cmd,
		grace:         m.opts.Grace,
		ring:          newRing(m.opts.Scrollback),
		subs:          map[int]chan []byte{},
		done:          make(chan struct{}),
		startedAt:     now,
		lastOut:       now,
		cleanupLeases: leases,
	}
}

func newID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Term is one live PTY plus its subscribers.
type Term struct {
	id    string
	spec  Spec
	pty   *os.File
	cmd   *exec.Cmd
	grace time.Duration
	write sync.Mutex

	mu       sync.Mutex
	ring     *ring
	subs     map[int]chan []byte
	nextSub  int
	lastOut  time.Time
	exitCode int
	exited   bool
	closed   bool

	startedAt time.Time
	done      chan struct{}

	// A non-nil set means the terminal has never been attached. Each outstanding
	// POST owns one lease. nil means a WebSocket claimed it permanently.
	cleanupLeases map[string]struct{}
}

func (t *Term) ID() string            { return t.id }
func (t *Term) Done() <-chan struct{} { return t.done }

func (t *Term) Write(p []byte) (int, error) {
	t.write.Lock()
	defer t.write.Unlock()

	t.mu.Lock()
	closed := t.closed || t.exited
	t.mu.Unlock()
	if closed {
		return 0, os.ErrClosed
	}
	return t.pty.Write(p)
}

func (t *Term) ExitCode() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.exitCode
}

func (t *Term) addCleanupLease() (string, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed || t.exited {
		return "", false
	}
	if t.cleanupLeases == nil {
		return "", true
	}
	lease := newID()
	t.cleanupLeases[lease] = struct{}{}
	return lease, true
}

func (t *Term) markClaimed() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed || t.exited {
		return false
	}
	t.cleanupLeases = nil
	return true
}

func (t *Term) releaseCleanupLease(lease string) (int, CloseLeaseResult) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if lease == "" || t.cleanupLeases == nil || t.closed || t.exited {
		return -1, LeaseMismatch
	}
	if _, ok := t.cleanupLeases[lease]; !ok {
		return -1, LeaseMismatch
	}
	delete(t.cleanupLeases, lease)
	if len(t.cleanupLeases) > 0 {
		return -1, LeaseReleased
	}
	t.cleanupLeases = nil
	t.closed = true
	return t.pid(), LeaseClosed
}

func (t *Term) Resize(cols, rows uint16) error { return resizePTY(t.pty, cols, rows) }

func (t *Term) pid() int {
	if t.cmd == nil || t.cmd.Process == nil {
		return -1
	}
	return t.cmd.Process.Pid
}

// Subscribe returns the scrollback plus a channel of subsequent output. The
// backlog is what makes re-attaching after closing the tab feel continuous.
//
// The channel is buffered and lossy by design: a browser that stopped reading
// must not wedge the PTY pump, which would in turn wedge the child process.
//
// It is always closed exactly once — by cancel, by the child exiting, or
// immediately if the child is already gone.
func (t *Term) Subscribe() ([]byte, <-chan []byte, func()) {
	ch := make(chan []byte, 64)

	t.mu.Lock()
	t.cleanupLeases = nil
	backlog := t.ring.bytes()
	if t.exited {
		// The child is gone and wait() has already closed every subscriber. Nobody
		// will ever close this one, so end the stream here.
		t.mu.Unlock()
		close(ch)
		return backlog, ch, func() {}
	}
	id := t.nextSub
	t.nextSub++
	t.subs[id] = ch
	t.mu.Unlock()

	var once sync.Once
	return backlog, ch, func() {
		once.Do(func() {
			t.mu.Lock()
			if c, ok := t.subs[id]; ok {
				delete(t.subs, id)
				close(c)
			}
			t.mu.Unlock()
		})
	}
}

func (t *Term) pump() {
	buf := make([]byte, 32<<10)
	for {
		n, err := t.pty.Read(buf)
		if n > 0 {
			b := append([]byte(nil), buf[:n]...)
			t.mu.Lock()
			t.ring.write(b)
			t.lastOut = time.Now()
			for _, ch := range t.subs {
				select {
				case ch <- b:
				default: // slow subscriber: drop, never block the child
				}
			}
			t.mu.Unlock()
		}
		if err != nil {
			return // EIO on close is normal
		}
	}
}

func (t *Term) wait(onExit func()) {
	err := t.cmd.Wait()
	code := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	} else if err != nil {
		code = -1
	}

	t.mu.Lock()
	t.exitCode = code
	// exited is what stops close() from signalling a pid that has been reaped and
	// may already belong to somebody else.
	t.exited = true
	for id, ch := range t.subs {
		delete(t.subs, id)
		close(ch)
	}
	t.mu.Unlock()

	// Closing the pty ends pump's Read; only after that is no goroutine left
	// holding this Term.
	_ = t.pty.Close()
	close(t.done)
	onExit()
}

func (t *Term) close() {
	t.mu.Lock()
	if t.closed || t.exited {
		t.mu.Unlock()
		return
	}
	t.closed = true
	t.cleanupLeases = nil
	pid := t.pid()
	t.mu.Unlock()

	// terminate blocks for up to grace; never hold the lock across it.
	terminate(pid, t.grace, t.done)
}

func (t *Term) idleSince(now time.Time) time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.subs) > 0 {
		return 0
	}
	return now.Sub(t.lastOut)
}

func (t *Term) info() Info {
	t.mu.Lock()
	defer t.mu.Unlock()
	return Info{
		ID: t.id, Project: t.spec.Project, Engine: t.spec.Engine,
		SessionID: t.spec.SessionID, BatchID: t.spec.BatchID,
		StartedAt: t.startedAt, Attached: len(t.subs),
	}
}

// ring is a fixed-size scrollback. Its size is the memory bound of the terminal
// layer: Max terminals x Scrollback bytes, and nothing else grows.
type ring struct {
	buf  []byte
	size int
}

func newRing(size int) *ring { return &ring{size: size} }

func (r *ring) write(b []byte) {
	r.buf = append(r.buf, b...)
	if len(r.buf) > r.size {
		r.buf = append([]byte(nil), r.buf[len(r.buf)-r.size:]...)
	}
}

func (r *ring) bytes() []byte { return append([]byte(nil), r.buf...) }

var _ io.Writer = (*Term)(nil)

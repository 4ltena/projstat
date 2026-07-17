package term

import (
	"errors"
	"sort"
	"sync"
	"time"
)

const MaxBatchInputBytes = 16 << 10

var (
	ErrEmptyBatch      = errors.New("term: empty batch")
	ErrDuplicateTarget = errors.New("term: duplicate batch target")
	ErrNoSuchBatch     = errors.New("term: no such batch")
	ErrNotInBatch      = errors.New("term: terminal does not belong to batch")
	ErrInputTooLarge   = errors.New("term: batch input is too large")
)

type BatchTerminalState string

const (
	BatchTerminalRunning BatchTerminalState = "running"
	BatchTerminalExited  BatchTerminalState = "exited"
)

type BatchTerminalInfo struct {
	ID      string             `json:"id"`
	Project string             `json:"project"`
	State   BatchTerminalState `json:"state"`
}

type BatchInfo struct {
	ID        string              `json:"id"`
	CreatedAt time.Time           `json:"createdAt"`
	Terminals []BatchTerminalInfo `json:"terminals"`
}

type BatchWriteStatus string

const (
	BatchWriteWritten BatchWriteStatus = "written"
	BatchWriteExited  BatchWriteStatus = "exited"
	BatchWriteFailed  BatchWriteStatus = "failed"
)

type BatchWriteResult struct {
	ID      string           `json:"id"`
	Project string           `json:"project"`
	Status  BatchWriteStatus `json:"status"`
	Written int              `json:"written"`
}

type BatchCloseStatus string

const (
	BatchCloseStopped BatchCloseStatus = "stopped"
	BatchCloseExited  BatchCloseStatus = "exited"
)

type BatchCloseResult struct {
	ID      string           `json:"id"`
	Project string           `json:"project"`
	Status  BatchCloseStatus `json:"status"`
}

type batchTerminal struct {
	id      string
	project string
	state   BatchTerminalState
}

type batch struct {
	id        string
	createdAt time.Time
	terminals map[string]*batchTerminal
	order     []string
}

func (b *batch) markExited(id string) {
	if t := b.terminals[id]; t != nil {
		t.state = BatchTerminalExited
	}
}

func (b *batch) allExited() bool {
	for _, t := range b.terminals {
		if t.state == BatchTerminalRunning {
			return false
		}
	}
	return true
}

func (b *batch) info() BatchInfo {
	terms := make([]BatchTerminalInfo, 0, len(b.order))
	for _, id := range b.order {
		t := b.terminals[id]
		terms = append(terms, BatchTerminalInfo{ID: t.id, Project: t.project, State: t.state})
	}
	return BatchInfo{ID: b.id, CreatedAt: b.createdAt, Terminals: terms}
}

// OpenBatch atomically reserves capacity for and starts one dedicated login
// shell per project. Batch terminals are never reused by individual opens. If
// any start fails, every process created by this call is reaped before return.
func (m *Manager) OpenBatch(specs []Spec) (BatchInfo, error) {
	if !ptySupported {
		return BatchInfo{}, ErrUnsupported
	}
	if len(specs) == 0 {
		return BatchInfo{}, ErrEmptyBatch
	}

	targets := append([]Spec(nil), specs...)
	sort.Slice(targets, func(i, j int) bool { return targets[i].Project < targets[j].Project })
	argvs := make([][]string, len(targets))
	seen := make(map[string]struct{}, len(targets))
	for i := range targets {
		if targets[i].Project == "" {
			return BatchInfo{}, ErrEmptyBatch
		}
		if _, ok := seen[targets[i].Project]; ok {
			return BatchInfo{}, ErrDuplicateTarget
		}
		seen[targets[i].Project] = struct{}{}
		if targets[i].Engine != EngineShell || targets[i].SessionID != "" {
			return BatchInfo{}, ErrBadEngine
		}
		argv, err := BuildArgv(Shell(), targets[i].Engine, targets[i].SessionID)
		if err != nil {
			return BatchInfo{}, err
		}
		argvs[i] = argv
	}

	b := &batch{id: newID(), createdAt: time.Now(), terminals: map[string]*batchTerminal{}}
	started := make([]*Term, 0, len(targets))

	m.mu.Lock()
	if len(m.terms)+len(targets) > m.opts.Max {
		m.mu.Unlock()
		return BatchInfo{}, ErrTooMany
	}
	for i, spec := range targets {
		spec.BatchID = b.id
		f, cmd, err := startPTY(argvs[i], spec.Dir, 120, 40)
		if err != nil {
			for _, t := range started {
				delete(m.terms, t.id)
			}
			m.mu.Unlock()
			closeTermsAndWait(started)
			return BatchInfo{}, err
		}

		t := m.newTerm(spec, f, cmd, nil)
		m.terms[t.id] = t
		started = append(started, t)
		b.terminals[t.id] = &batchTerminal{id: t.id, project: spec.Project, state: BatchTerminalRunning}
		b.order = append(b.order, t.id)
		go t.pump()
		termID := t.id
		go t.wait(func() { m.drop(termID) })
	}
	m.batches[b.id] = b
	info := b.info()
	m.mu.Unlock()
	return info, nil
}

func (m *Manager) ListBatches() []BatchInfo {
	m.mu.Lock()
	out := make([]BatchInfo, 0, len(m.batches))
	for _, b := range m.batches {
		out = append(out, b.info())
	}
	m.mu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out
}

func (m *Manager) Batch(id string) (BatchInfo, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.batches[id]
	if b == nil {
		return BatchInfo{}, false
	}
	return b.info(), true
}

// WriteBatch writes the exact byte slice to the requested running terminals in
// project order. It never retries: a retry after a partial write could execute
// the same command twice.
func (m *Manager) WriteBatch(batchID string, terminalIDs []string, data []byte) ([]BatchWriteResult, error) {
	if len(data) > MaxBatchInputBytes {
		return nil, ErrInputTooLarge
	}
	if len(terminalIDs) == 0 {
		return nil, ErrEmptyBatch
	}

	type target struct {
		id      string
		project string
		state   BatchTerminalState
		term    *Term
	}
	targets := make([]target, 0, len(terminalIDs))
	seen := make(map[string]struct{}, len(terminalIDs))

	m.mu.Lock()
	b := m.batches[batchID]
	if b == nil {
		m.mu.Unlock()
		return nil, ErrNoSuchBatch
	}
	for _, id := range terminalIDs {
		if _, ok := seen[id]; ok {
			m.mu.Unlock()
			return nil, ErrDuplicateTarget
		}
		seen[id] = struct{}{}
		meta := b.terminals[id]
		if meta == nil {
			m.mu.Unlock()
			return nil, ErrNotInBatch
		}
		targets = append(targets, target{
			id: meta.id, project: meta.project, state: meta.state, term: m.terms[id],
		})
	}
	m.mu.Unlock()

	sort.Slice(targets, func(i, j int) bool { return targets[i].project < targets[j].project })
	results := make([]BatchWriteResult, 0, len(targets))
	for _, target := range targets {
		result := BatchWriteResult{ID: target.id, Project: target.project}
		if target.state == BatchTerminalExited || target.term == nil {
			result.Status = BatchWriteExited
			results = append(results, result)
			continue
		}
		n, err := target.term.Write(data)
		result.Written = n
		if err != nil {
			result.Status = BatchWriteFailed
		} else {
			result.Status = BatchWriteWritten
		}
		results = append(results, result)
	}
	return results, nil
}

// CloseBatch removes the batch from the control surface, terminates only its
// owned process groups, and waits for every child to be reaped.
func (m *Manager) CloseBatch(id string) ([]BatchCloseResult, error) {
	m.mu.Lock()
	b := m.batches[id]
	if b == nil {
		m.mu.Unlock()
		return nil, ErrNoSuchBatch
	}
	delete(m.batches, id)

	terms := make([]*Term, 0, len(b.order))
	results := make([]BatchCloseResult, 0, len(b.order))
	for _, termID := range b.order {
		meta := b.terminals[termID]
		result := BatchCloseResult{ID: meta.id, Project: meta.project}
		if t := m.terms[termID]; t != nil && meta.state == BatchTerminalRunning {
			terms = append(terms, t)
			result.Status = BatchCloseStopped
		} else {
			result.Status = BatchCloseExited
		}
		results = append(results, result)
	}
	m.mu.Unlock()

	closeTermsAndWait(terms)
	return results, nil
}

func closeTermsAndWait(terms []*Term) {
	var wg sync.WaitGroup
	for _, t := range terms {
		wg.Add(1)
		go func() {
			defer wg.Done()
			t.close()
			<-t.done
		}()
	}
	wg.Wait()
}

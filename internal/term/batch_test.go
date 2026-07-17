//go:build !windows

package term

import (
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestOpenBatchCreatesDedicatedSortedShells(t *testing.T) {
	m := NewManager(Options{Max: 4, Grace: 100 * time.Millisecond})
	t.Cleanup(m.CloseAll)
	dir := t.TempDir()

	individual, err := m.Open(Spec{Project: "a", Dir: dir, Engine: EngineShell})
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.OpenBatch([]Spec{
		{Project: "b", Dir: dir, Engine: EngineShell},
		{Project: "a", Dir: dir, Engine: EngineShell},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Terminals) != 2 {
		t.Fatalf("terminals = %d, want 2", len(b.Terminals))
	}
	if b.Terminals[0].Project != "a" || b.Terminals[1].Project != "b" {
		t.Fatalf("projects = %#v, want sorted a,b", b.Terminals)
	}
	if b.Terminals[0].ID == individual.ID() {
		t.Fatal("batch reused an individual terminal")
	}
	if got := len(m.List()); got != 3 {
		t.Fatalf("List has %d terminals, want 3", got)
	}
	for _, info := range m.List() {
		if info.ID != individual.ID() && info.BatchID != b.ID {
			t.Errorf("batch terminal %q has BatchID %q, want %q", info.ID, info.BatchID, b.ID)
		}
	}
}

func TestOpenBatchRejectsCapacityWithoutPartialStart(t *testing.T) {
	m := NewManager(Options{Max: 2, Grace: 100 * time.Millisecond})
	t.Cleanup(m.CloseAll)
	dir := t.TempDir()
	if _, err := m.Open(Spec{Project: "individual", Dir: dir, Engine: EngineShell}); err != nil {
		t.Fatal(err)
	}

	_, err := m.OpenBatch([]Spec{
		{Project: "a", Dir: dir, Engine: EngineShell},
		{Project: "b", Dir: dir, Engine: EngineShell},
	})
	if !errors.Is(err, ErrTooMany) {
		t.Fatalf("err = %v, want ErrTooMany", err)
	}
	if got := len(m.List()); got != 1 {
		t.Fatalf("List has %d terminals, want the original only", got)
	}
	if got := len(m.ListBatches()); got != 0 {
		t.Fatalf("ListBatches has %d entries after rejected start", got)
	}
}

func TestOpenBatchRollsBackStartedProcesses(t *testing.T) {
	m := NewManager(Options{Max: 4, Grace: 100 * time.Millisecond})
	t.Cleanup(m.CloseAll)
	good := t.TempDir()
	bad := filepath.Join(t.TempDir(), "missing")

	_, err := m.OpenBatch([]Spec{
		{Project: "a", Dir: good, Engine: EngineShell},
		{Project: "b", Dir: bad, Engine: EngineShell},
	})
	if err == nil {
		t.Fatal("OpenBatch succeeded with a missing directory")
	}
	if got := len(m.List()); got != 0 {
		t.Fatalf("List has %d terminals after rollback", got)
	}
	if got := len(m.ListBatches()); got != 0 {
		t.Fatalf("ListBatches has %d entries after rollback", got)
	}
}

func TestOpenBatchValidatesTargetsBeforeStarting(t *testing.T) {
	m := NewManager(Options{Max: 4})
	dir := t.TempDir()

	for _, tc := range []struct {
		name  string
		specs []Spec
		want  error
	}{
		{name: "empty", want: ErrEmptyBatch},
		{name: "duplicate", specs: []Spec{
			{Project: "a", Dir: dir, Engine: EngineShell},
			{Project: "a", Dir: dir, Engine: EngineShell},
		}, want: ErrDuplicateTarget},
		{name: "claude", specs: []Spec{{Project: "a", Dir: dir, Engine: EngineClaude}}, want: ErrBadEngine},
		{name: "session", specs: []Spec{{Project: "a", Dir: dir, Engine: EngineShell, SessionID: "x"}}, want: ErrBadEngine},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := m.OpenBatch(tc.specs)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if got := len(m.List()); got != 0 {
				t.Fatalf("validation started %d terminals", got)
			}
		})
	}
}

func TestWriteBatchWritesExactBytesInProjectOrder(t *testing.T) {
	m := NewManager(Options{Max: 3, Grace: 100 * time.Millisecond})
	t.Cleanup(m.CloseAll)
	dirA := t.TempDir()
	dirB := t.TempDir()
	b, err := m.OpenBatch([]Spec{
		{Project: "b", Dir: dirB, Engine: EngineShell},
		{Project: "a", Dir: dirA, Engine: EngineShell},
	})
	if err != nil {
		t.Fatal(err)
	}

	type subscription struct {
		project string
		out     <-chan []byte
	}
	subs := make([]subscription, 0, len(b.Terminals))
	ids := make([]string, 0, len(b.Terminals))
	for i := len(b.Terminals) - 1; i >= 0; i-- {
		info := b.Terminals[i]
		tm, ok := m.Get(info.ID)
		if !ok {
			t.Fatalf("terminal %q disappeared", info.ID)
		}
		_, out, cancel := tm.Subscribe()
		t.Cleanup(cancel)
		subs = append(subs, subscription{project: info.Project, out: out})
		ids = append(ids, info.ID)
	}

	data := []byte("printf 'BATCH:%s\\n' \"$PWD\"\n")
	results, err := m.WriteBatch(b.ID, ids, data)
	if err != nil {
		t.Fatal(err)
	}
	if results[0].Project != "a" || results[1].Project != "b" {
		t.Fatalf("result order = %#v, want a,b", results)
	}
	for _, result := range results {
		if result.Status != BatchWriteWritten || result.Written != len(data) {
			t.Errorf("result = %#v, want written %d", result, len(data))
		}
	}

	canonicalA, err := filepath.EvalSymlinks(dirA)
	if err != nil {
		t.Fatal(err)
	}
	canonicalB, err := filepath.EvalSymlinks(dirB)
	if err != nil {
		t.Fatal(err)
	}
	wantDir := map[string]string{"a": canonicalA, "b": canonicalB}
	for _, sub := range subs {
		waitForTermOutput(t, sub.out, "BATCH:"+wantDir[sub.project])
	}
}

func TestWriteBatchRejectsForeignDuplicateAndLargeTargets(t *testing.T) {
	m := NewManager(Options{Max: 3, Grace: 100 * time.Millisecond})
	t.Cleanup(m.CloseAll)
	dir := t.TempDir()
	one, err := m.OpenBatch([]Spec{{Project: "a", Dir: dir, Engine: EngineShell}})
	if err != nil {
		t.Fatal(err)
	}
	two, err := m.OpenBatch([]Spec{{Project: "b", Dir: dir, Engine: EngineShell}})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := m.WriteBatch(one.ID, []string{two.Terminals[0].ID}, []byte(":")); !errors.Is(err, ErrNotInBatch) {
		t.Fatalf("foreign terminal err = %v, want ErrNotInBatch", err)
	}
	id := one.Terminals[0].ID
	if _, err := m.WriteBatch(one.ID, []string{id, id}, []byte(":")); !errors.Is(err, ErrDuplicateTarget) {
		t.Fatalf("duplicate terminal err = %v, want ErrDuplicateTarget", err)
	}
	if _, err := m.WriteBatch(one.ID, []string{id}, make([]byte, MaxBatchInputBytes+1)); !errors.Is(err, ErrInputTooLarge) {
		t.Fatalf("large input err = %v, want ErrInputTooLarge", err)
	}
}

func TestWriteBatchReportsExitedTerminal(t *testing.T) {
	m := NewManager(Options{Max: 2, Grace: 100 * time.Millisecond})
	t.Cleanup(m.CloseAll)
	dir := t.TempDir()
	b, err := m.OpenBatch([]Spec{
		{Project: "a", Dir: dir, Engine: EngineShell},
		{Project: "b", Dir: dir, Engine: EngineShell},
	})
	if err != nil {
		t.Fatal(err)
	}
	exiting, _ := m.Get(b.Terminals[0].ID)
	if _, err := exiting.Write([]byte("exit\n")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-exiting.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("terminal did not exit")
	}

	ids := []string{b.Terminals[1].ID, b.Terminals[0].ID}
	results, err := m.WriteBatch(b.ID, ids, []byte(":"))
	if err != nil {
		t.Fatal(err)
	}
	if results[0].Status != BatchWriteExited || results[1].Status != BatchWriteWritten {
		t.Fatalf("results = %#v, want exited then written", results)
	}
}

func TestCloseBatchStopsOnlyOwnedProcesses(t *testing.T) {
	m := NewManager(Options{Max: 3, Grace: 100 * time.Millisecond})
	t.Cleanup(m.CloseAll)
	dir := t.TempDir()
	individual, err := m.Open(Spec{Project: "a", Dir: dir, Engine: EngineShell})
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.OpenBatch([]Spec{
		{Project: "a", Dir: dir, Engine: EngineShell},
		{Project: "b", Dir: dir, Engine: EngineShell},
	})
	if err != nil {
		t.Fatal(err)
	}

	results, err := m.CloseBatch(b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 || results[0].Status != BatchCloseStopped || results[1].Status != BatchCloseStopped {
		t.Fatalf("close results = %#v", results)
	}
	if _, ok := m.Get(individual.ID()); !ok {
		t.Fatal("CloseBatch stopped the individual terminal")
	}
	for _, info := range b.Terminals {
		if _, ok := m.Get(info.ID); ok {
			t.Errorf("batch terminal %q remains registered", info.ID)
		}
	}
	if _, ok := m.Batch(b.ID); ok {
		t.Fatal("closed batch remains registered")
	}
}

func TestBatchDisappearsAfterAllTermsExit(t *testing.T) {
	m := NewManager(Options{Max: 2, Grace: 100 * time.Millisecond})
	t.Cleanup(m.CloseAll)
	dir := t.TempDir()
	b, err := m.OpenBatch([]Spec{
		{Project: "a", Dir: dir, Engine: EngineShell},
		{Project: "b", Dir: dir, Engine: EngineShell},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, info := range b.Terminals {
		tm, ok := m.Get(info.ID)
		if !ok {
			t.Fatalf("terminal %q disappeared early", info.ID)
		}
		if _, err := tm.Write([]byte("exit\n")); err != nil {
			t.Fatal(err)
		}
		select {
		case <-tm.Done():
		case <-time.After(5 * time.Second):
			t.Fatalf("terminal %q did not exit", info.ID)
		}
	}
	if _, ok := m.Batch(b.ID); ok {
		t.Fatal("batch remains registered after every terminal exited")
	}
	if got := len(m.ListBatches()); got != 0 {
		t.Fatalf("ListBatches has %d entries, want 0", got)
	}
}

func TestConcurrentBatchAndIndividualOpenRespectMax(t *testing.T) {
	m := NewManager(Options{Max: 2, Grace: 100 * time.Millisecond})
	t.Cleanup(m.CloseAll)
	dir := t.TempDir()
	start := make(chan struct{})
	var wg sync.WaitGroup
	var batchErr, individualErr error
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		_, batchErr = m.OpenBatch([]Spec{
			{Project: "a", Dir: dir, Engine: EngineShell},
			{Project: "b", Dir: dir, Engine: EngineShell},
		})
	}()
	go func() {
		defer wg.Done()
		<-start
		_, individualErr = m.Open(Spec{Project: "c", Dir: dir, Engine: EngineShell})
	}()
	close(start)
	wg.Wait()

	if got := len(m.List()); got > 2 {
		t.Fatalf("opened %d terminals with Max=2", got)
	}
	if batchErr == nil && individualErr == nil {
		t.Fatal("both opens succeeded despite requiring three terminal slots")
	}
	if batchErr != nil && !errors.Is(batchErr, ErrTooMany) {
		t.Fatalf("batch err = %v, want ErrTooMany or nil", batchErr)
	}
	if individualErr != nil && !errors.Is(individualErr, ErrTooMany) {
		t.Fatalf("individual err = %v, want ErrTooMany or nil", individualErr)
	}
}

func waitForTermOutput(t *testing.T, out <-chan []byte, want string) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	var got strings.Builder
	for {
		select {
		case chunk, ok := <-out:
			if !ok {
				t.Fatalf("terminal exited before %q; got %q", want, got.String())
			}
			got.Write(chunk)
			if strings.Contains(got.String(), want) {
				return
			}
		case <-deadline:
			t.Fatalf("terminal never printed %q; got %q", want, got.String())
		}
	}
}

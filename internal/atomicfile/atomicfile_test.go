package atomicfile

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestWriteCreatesTheFileWithTheGivenMode(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.json")
	if err := Write(p, []byte(`{"a":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", fi.Mode().Perm())
	}
	b, _ := os.ReadFile(p)
	if string(b) != `{"a":1}` {
		t.Errorf("content = %q", b)
	}
}

func TestWriteReplacesAnExistingFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.json")
	if err := os.WriteFile(p, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Write(p, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if string(b) != "new" {
		t.Errorf("content = %q, want new", b)
	}
}

func TestWriteLeavesNoTempFilesBehind(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.json")
	if err := Write(p, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("directory holds %d entries, want just the target", len(entries))
	}
}

func TestConcurrentWritesLeaveAValidFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.json")
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = Write(p, []byte(`{"complete":true}`), 0o600)
		}()
	}
	wg.Wait()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{"complete":true}` {
		t.Errorf("a concurrent write left a torn file: %q", b)
	}
}

func TestWriteFailsWhenTheDirectoryIsMissing(t *testing.T) {
	p := filepath.Join(t.TempDir(), "nope", "a.json")
	if err := Write(p, []byte("x"), 0o600); err == nil {
		t.Error("want an error for a missing directory")
	}
}

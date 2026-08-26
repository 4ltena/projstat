package annot

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/4ltena/projstat/internal/model"
)

func TestOpenOnAnEmptyDirectoryStartsEmpty(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(s.All()) != 0 {
		t.Errorf("All() = %v, want empty", s.All())
	}
}

func TestSetThenReopenKeepsTheValue(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := model.Annotation{Priority: 2, Note: "feat/console の決着待ち", Pinned: true}
	if err := s.Set("tools/projstat", want); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.Get("tools/projstat"); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestSetWritesModeSixHundred(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	if err := s.Set("a", model.Annotation{Priority: 1}); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", fi.Mode().Perm())
	}
}

func TestSetWithAZeroAnnotationRemovesTheEntry(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	if err := s.Set("a", model.Annotation{Priority: 3}); err != nil {
		t.Fatal(err)
	}
	if err := s.Set("a", model.Annotation{}); err != nil {
		t.Fatal(err)
	}
	if len(s.All()) != 0 {
		t.Errorf("All() = %v, want the cleared entry gone rather than stored as zeros", s.All())
	}
}

func TestOpenOnCorruptJSONStartsEmptyWithoutDeletingTheFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, FileName)
	if err := os.WriteFile(p, []byte("{ not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatalf("a corrupt store must not stop the board: %v", err)
	}
	if len(s.All()) != 0 {
		t.Error("want an empty store")
	}
	if _, err := os.Stat(p); err != nil {
		t.Error("the unreadable file must be left on disk for the user to inspect")
	}
}

func TestOpenRejectsAnUnknownSchemaVersion(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName),
		[]byte(`{"schemaVersion":99,"projects":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.All()) != 0 {
		t.Error("a future schema must be ignored, not guessed at")
	}
}

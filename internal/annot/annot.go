// Package annot stores what the operator added on top of what was derived:
// priority, snooze, a note, a pin.
//
// It lives outside every project, because it is not part of any of them. A
// board that dirtied 100 repositories to record "look at this one later" would
// be worse than no board.
package annot

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

	"github.com/4ltena/projstat/internal/atomicfile"
	"github.com/4ltena/projstat/internal/model"
)

// FileName is the store's name inside the projstat state directory.
const FileName = "annotations.json"

// SchemaVersion is bumped only for a change readers cannot absorb.
const SchemaVersion = 1

type file struct {
	SchemaVersion int                         `json:"schemaVersion"`
	Projects      map[string]model.Annotation `json:"projects"`
}

// Store is the in-memory copy plus the file behind it.
type Store struct {
	mu    sync.RWMutex
	dir   string
	items map[string]model.Annotation
}

// Open loads the store, treating every failure to read as an empty store.
//
// An unreadable annotations file must never stop the board from opening: the
// annotations are a convenience, and the projects are the point. The
// unreadable file is left alone so it can be inspected.
func Open(dir string) (*Store, error) {
	s := &Store{dir: dir, items: map[string]model.Annotation{}}

	b, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		return s, nil
	}
	var f file
	if err := json.Unmarshal(b, &f); err != nil {
		return s, nil
	}
	if f.SchemaVersion != SchemaVersion {
		return s, nil
	}
	for k, v := range f.Projects {
		s.items[k] = v
	}
	return s, nil
}

// All returns a copy, so a caller cannot mutate the store by holding the map.
func (s *Store) All() map[string]model.Annotation {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]model.Annotation, len(s.items))
	for k, v := range s.items {
		out[k] = v
	}
	return out
}

// Get returns path's annotation, or the zero value if it has none.
func (s *Store) Get(path string) model.Annotation {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.items[path]
}

// Set records one project's annotation and writes the whole file.
//
// A zero annotation deletes the entry rather than storing zeros: an entry that
// says nothing should not survive to confuse the next reader.
func (s *Store) Set(path string, a model.Annotation) error {
	s.mu.Lock()
	if a == (model.Annotation{}) {
		delete(s.items, path)
	} else {
		s.items[path] = a
	}
	f := file{SchemaVersion: SchemaVersion, Projects: map[string]model.Annotation{}}
	for k, v := range s.items {
		f.Projects[k] = v
	}
	s.mu.Unlock()

	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	return atomicfile.Write(filepath.Join(s.dir, FileName), b, 0o600)
}

package tui

import "github.com/4ltena/projstat/internal/model"

// change is one annotation value to apply.
type change struct {
	Path  string
	Value model.Annotation
}

type edit struct {
	path   string
	before model.Annotation
	after  model.Annotation
}

// UndoStack covers annotation edits and nothing else.
//
// Filesystem and git operations are deliberately outside its scope: an undo
// that sometimes reverses a merge and sometimes reverses a priority is a key
// nobody can press with confidence.
type UndoStack struct {
	edits []edit
	pos   int // number of applied edits
	limit int
}

func NewUndoStack(limit int) *UndoStack {
	if limit < 1 {
		limit = 1
	}
	return &UndoStack{limit: limit}
}

// Push records an applied edit, discarding any redo branch.
func (u *UndoStack) Push(path string, before, after model.Annotation) {
	u.edits = u.edits[:u.pos]
	u.edits = append(u.edits, edit{path: path, before: before, after: after})
	if len(u.edits) > u.limit {
		u.edits = u.edits[len(u.edits)-u.limit:]
	}
	u.pos = len(u.edits)
}

// Undo yields the value to restore.
func (u *UndoStack) Undo() (change, bool) {
	if u.pos == 0 {
		return change{}, false
	}
	u.pos--
	e := u.edits[u.pos]
	return change{Path: e.path, Value: e.before}, true
}

// Redo yields the value to re-apply.
func (u *UndoStack) Redo() (change, bool) {
	if u.pos >= len(u.edits) {
		return change{}, false
	}
	e := u.edits[u.pos]
	u.pos++
	return change{Path: e.path, Value: e.after}, true
}

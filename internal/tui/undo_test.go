package tui

import (
	"testing"

	"github.com/4ltena/projstat/internal/model"
)

func TestUndoReturnsThePreviousValue(t *testing.T) {
	u := NewUndoStack(10)
	u.Push("a", model.Annotation{}, model.Annotation{Priority: 2})

	c, ok := u.Undo()
	if !ok {
		t.Fatal("Undo() reported nothing to undo")
	}
	if c.Path != "a" || c.Value != (model.Annotation{}) {
		t.Errorf("got %+v, want the value before the edit", c)
	}
}

func TestRedoReturnsTheUndoneValue(t *testing.T) {
	u := NewUndoStack(10)
	u.Push("a", model.Annotation{}, model.Annotation{Priority: 2})
	u.Undo()

	c, ok := u.Redo()
	if !ok {
		t.Fatal("Redo() reported nothing to redo")
	}
	if c.Value != (model.Annotation{Priority: 2}) {
		t.Errorf("got %+v, want the value after the edit", c)
	}
}

func TestUndoOnAnEmptyStackReportsFalse(t *testing.T) {
	if _, ok := NewUndoStack(10).Undo(); ok {
		t.Error("Undo() on an empty stack must report false")
	}
}

func TestANewEditClearsTheRedoBranch(t *testing.T) {
	u := NewUndoStack(10)
	u.Push("a", model.Annotation{}, model.Annotation{Priority: 1})
	u.Undo()
	u.Push("b", model.Annotation{}, model.Annotation{Priority: 3})

	if _, ok := u.Redo(); ok {
		t.Error("editing after an undo must discard the redo branch")
	}
}

func TestTheStackIsBounded(t *testing.T) {
	u := NewUndoStack(2)
	for i := 1; i <= 5; i++ {
		u.Push("a", model.Annotation{}, model.Annotation{Priority: i})
	}
	n := 0
	for {
		if _, ok := u.Undo(); !ok {
			break
		}
		n++
	}
	if n != 2 {
		t.Errorf("undid %d edits, want the limit of 2", n)
	}
}

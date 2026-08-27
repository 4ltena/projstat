package tui

import (
	"github.com/4ltena/projstat/internal/model"
	"github.com/4ltena/projstat/internal/tui/render"
	"github.com/4ltena/projstat/internal/tui/state"
)

// Tasks lists the selected project's own checklist. Unlike the other three
// panels it has no row source of its own within a Snapshot — which project
// it shows comes from outside, via SetProject.
//
// SetProject is called by app.go's redraw, every frame, with whichever
// project the Attention or Projects panel currently has selected while one
// of them has focus (never both at once, since only one panel is focused at
// a time). See dashboard.syncTasksProject.
type Tasks struct {
	list
	project    state.Row
	hasProject bool
	tasks      []model.Task
}

func NewTasks() *Tasks {
	t := &Tasks{}
	t.number, t.name = 4, "Tasks"
	return t
}

func (t *Tasks) Key() string { return "tasks" }

// SetProject points Tasks at a different project. The cursor only resets
// when the project actually changes: this is called every frame the
// Attention or Projects panel has focus, and the common case is the same
// project again, which must not keep bouncing the cursor back to the top.
func (t *Tasks) SetProject(r state.Row) {
	changed := !t.hasProject || t.project.Path != r.Path
	t.project = r
	t.hasProject = true
	if changed {
		t.cursor = 0
		t.top = 0
	}
}

func (t *Tasks) Render(s state.Snapshot, w, h int) []string {
	if !t.hasProject {
		return emptyLines("no tasks recorded", w, h)
	}
	t.tasks = t.project.Signals.Tasks
	t.clamp(len(t.tasks), h)
	if len(t.tasks) == 0 {
		return emptyLines("no tasks recorded", w, h)
	}
	rows := t.window(t.tasks, h)
	lines := render.TaskList(rows, w)
	return colorizeRows(lines, t.cursor-t.top, func(i int) string {
		return taskMarkColor(rows[i].State)
	})
}

// Selected reflects the project Tasks is currently showing, so the main
// panel keeps that project's detail on screen while Tasks has focus instead
// of going blank — a task is not itself a row the main panel knows how to
// render.
func (t *Tasks) Selected() string {
	if !t.hasProject {
		return ""
	}
	return t.project.Path
}

func (t *Tasks) Bindings() BindingSet {
	return t.searchBindings(BindingSet{
		{Keys: []string{"j", "Down"}, Description: "down"},
		{Keys: []string{"k", "Up"}, Description: "up"},
	})
}

// SearchRows is the text "/" matches against for this panel — each task's
// own title.
func (t *Tasks) SearchRows() []string {
	out := make([]string, len(t.tasks))
	for i, task := range t.tasks {
		out[i] = task.Title
	}
	return out
}

// window is Tasks' own viewport slice: list.window is specific to
// []state.Row, and a task list is a different element type.
func (t *Tasks) window(tasks []model.Task, height int) []model.Task {
	end := t.top + height
	if end > len(tasks) {
		end = len(tasks)
	}
	if t.top > end {
		return nil
	}
	return tasks[t.top:end]
}

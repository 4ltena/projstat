package tui

import (
	"fmt"
	"sync"

	"github.com/4ltena/projstat/internal/tui/render"
)

// Log is the small panel under the main one, toggled with @.
//
// lazygit streams the git subprocesses it ran. This board has no
// subprocesses to stream on most frames, so it streams what actually
// happened instead: recomputes, session transitions, cmux calls, annotation
// edits. A spinner would say less.
type Log struct {
	mu       sync.Mutex
	entries  []logEntry
	capacity int
}

type logEntry struct {
	kind string
	text string
}

func NewLog(capacity int) *Log {
	if capacity < 1 {
		capacity = 1
	}
	return &Log{capacity: capacity}
}

// Add records one event. It is safe to call from the goroutine that refreshes
// the board.
func (l *Log) Add(kind, text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = append(l.entries, logEntry{kind: kind, text: text})
	if len(l.entries) > l.capacity {
		l.entries = l.entries[len(l.entries)-l.capacity:]
	}
}

// Lines renders oldest first, each exactly w columns wide.
func (l *Log) Lines(w int) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]string, 0, len(l.entries))
	for _, e := range l.entries {
		out = append(out, render.Pad(fmt.Sprintf("%-5s %s", e.kind, e.text), w))
	}
	return out
}

// Package handoff reads a project's HANDOFF.md — the note the previous session
// left behind.
//
// The convention is not yet in use anywhere: a project without one is the
// normal case, not an error.
package handoff

import (
	"os"
	"path/filepath"
	"unicode/utf8"
)

// MaxBytes bounds the excerpt. The pane shows where the last session stopped,
// not the whole document.
const MaxBytes = 2000

// candidates are searched in order. The first hit wins.
var candidates = []string{
	"docs/HANDOFF.md",
	"HANDOFF.md",
	".superpowers/HANDOFF.md",
}

// Read returns the head of the project's HANDOFF, and the relative path it came
// from. The text is returned raw: the caller escapes it. Nothing here renders
// Markdown — a renderer in the dashboard would be a new XSS surface, and the
// excerpt reads fine as monospaced text.
func Read(projectDir string) (string, string, bool) {
	for _, rel := range candidates {
		b, err := os.ReadFile(filepath.Join(projectDir, filepath.FromSlash(rel)))
		if err != nil {
			continue
		}
		return truncate(string(b)), rel, true
	}
	return "", "", false
}

func truncate(s string) string {
	if len(s) <= MaxBytes {
		return s
	}
	cut := s[:MaxBytes]
	for len(cut) > 0 && !utf8.ValidString(cut) {
		cut = cut[:len(cut)-1] // 文字の途中で切らない
	}
	return cut + "…"
}

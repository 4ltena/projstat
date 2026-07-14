// Package transcript indexes the on-disk conversation logs written by Claude
// Code and Codex, and maps them onto configured projects.
//
// The index is read-only and lives only in memory. Nothing here is ever written
// back to disk: the hook contract forbids persisting conversation-derived data,
// and reading is a different act from recording.
package transcript

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/4ltena/projstat/internal/config"
)

// Engine names the CLI that produced a transcript.
type Engine string

const (
	EngineClaude Engine = "claude"
	EngineCodex  Engine = "codex"
)

// Session is one conversation on disk.
//
// File is deliberately absent from the JSON: the browser has no need for a
// filesystem path, and handing it one is the first step toward an API that
// reads arbitrary files.
type Session struct {
	Engine    Engine    `json:"engine"`
	ID        string    `json:"id"`  // what `claude --resume` / `codex resume` takes
	Cwd       string    `json:"cwd"` // as recorded inside the transcript
	Title     string    `json:"title"`
	StartedAt time.Time `json:"startedAt"`
	UpdatedAt time.Time `json:"updatedAt"`

	File string `json:"-"`
}

// TitleMax bounds how much of a prompt we surface. The title is conversation
// content; it is shown, never stored.
const TitleMax = 120

const (
	reminderOpen  = "<system-reminder>"
	reminderClose = "</system-reminder>"
)

// clip folds whitespace and truncates to TitleMax runes. It also strips the
// <system-reminder> blocks the harness injects into the user's turn: they are
// not what the human typed, and a title made of them tells you nothing.
func clip(s string) string {
	s = stripReminders(s)
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > TitleMax {
		return string(r[:TitleMax]) + "…"
	}
	return s
}

// stripReminders removes every <system-reminder> block, innermost first.
//
// Pairing each opening tag with the *first* closing tag after it is wrong when
// the blocks nest: the outer open matches the inner close, and the inner body
// plus a bare closing tag survive into the title — leaking exactly the harness
// text this function exists to remove. Collapsing the innermost pair on each
// pass makes nesting depth irrelevant.
//
// An opening tag with no closing tag truncates the rest: the block is
// unterminated, so everything after it is reminder text.
func stripReminders(s string) string {
	for {
		end := strings.Index(s, reminderClose)
		if end < 0 {
			break
		}
		start := strings.LastIndex(s[:end], reminderOpen)
		if start < 0 {
			// A closing tag with no opening tag: drop the tag, keep the text.
			s = s[:end] + s[end+len(reminderClose):]
			continue
		}
		s = s[:start] + s[end+len(reminderClose):]
	}
	if i := strings.Index(s, reminderOpen); i >= 0 {
		return s[:i]
	}
	return s
}

// Index holds the in-memory transcript index. Refresh re-reads only the files
// whose (mtime, size) moved: a real ~/.claude/projects has 130+ directories and
// opening every file on every tick is waste.
type Index struct {
	claudeHome string
	codexHome  string

	mu       sync.RWMutex
	sessions map[string]Session // keyed by file path
	stamps   map[string]string  // file path -> "mtime:size"
	unmapped int
	reads    int // test-only counter: how many files were actually parsed. Guarded by mu like the rest of the index.
}

func New(claudeHome, codexHome string) *Index {
	return &Index{
		claudeHome: claudeHome,
		codexHome:  codexHome,
		sessions:   map[string]Session{},
		stamps:     map[string]string{},
	}
}

// DefaultHomes resolves where Claude Code and Codex keep their transcripts.
// The env overrides exist so tests never touch the real home directory.
func DefaultHomes() (claudeHome, codexHome string) {
	claudeHome = os.Getenv("PROJSTAT_CLAUDE_HOME")
	codexHome = os.Getenv("PROJSTAT_CODEX_HOME")
	home, err := os.UserHomeDir()
	if err != nil {
		return claudeHome, codexHome
	}
	if claudeHome == "" {
		claudeHome = filepath.Join(home, ".claude")
	}
	if codexHome == "" {
		codexHome = filepath.Join(home, ".codex")
	}
	return claudeHome, codexHome
}

// Refresh rescans both engines. Files that vanished are dropped from the index.
func (ix *Index) Refresh() {
	found := map[string]Session{}
	stamps := map[string]string{}

	walk := func(root string, parse func(string) (Session, bool), match func(base string) bool) {
		_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !match(filepath.Base(p)) {
				return nil
			}
			fi, err := d.Info()
			if err != nil {
				return nil
			}
			stamp := fmt.Sprintf("%d:%d", fi.ModTime().UnixNano(), fi.Size())
			stamps[p] = stamp

			ix.mu.RLock()
			old, hadOld := ix.sessions[p]
			sameStamp := ix.stamps[p] == stamp
			ix.mu.RUnlock()

			if hadOld && sameStamp {
				found[p] = old
				return nil
			}
			ix.mu.Lock()
			ix.reads++
			ix.mu.Unlock()
			if s, ok := parse(p); ok {
				found[p] = s
			}
			return nil
		})
	}

	walk(filepath.Join(ix.claudeHome, "projects"), parseClaude, func(b string) bool {
		return strings.HasSuffix(b, ".jsonl")
	})
	walk(filepath.Join(ix.codexHome, "sessions"), parseCodex, func(b string) bool {
		return strings.HasPrefix(b, "rollout-") && strings.HasSuffix(b, ".jsonl")
	})

	ix.mu.Lock()
	ix.sessions, ix.stamps = found, stamps
	ix.mu.Unlock()
}

// ByProject groups the index by configured project, newest first.
//
// The mapping goes through config.ResolveProject — the same resolver the event
// layer uses. It matches on path-segment boundaries, so a cwd inside a
// subdirectory lands in the project above it and "foo" never matches "foobar".
func (ix *Index) ByProject(root string, projects []config.Project) map[string][]Session {
	ix.mu.RLock()
	all := make([]Session, 0, len(ix.sessions))
	for _, s := range ix.sessions {
		all = append(all, s)
	}
	ix.mu.RUnlock()

	out := map[string][]Session{}
	unmapped := 0
	for _, s := range all {
		pc, ok := config.ResolveProject(s.Cwd, root, projects)
		if !ok {
			unmapped++
			continue
		}
		out[pc.Path] = append(out[pc.Path], s)
	}
	for k := range out {
		v := out[k]
		sort.SliceStable(v, func(i, j int) bool {
			if !v[i].UpdatedAt.Equal(v[j].UpdatedAt) {
				return v[i].UpdatedAt.After(v[j].UpdatedAt)
			}
			return v[i].StartedAt.After(v[j].StartedAt)
		})
		out[k] = v
	}

	ix.mu.Lock()
	ix.unmapped = unmapped
	ix.mu.Unlock()
	return out
}

func (ix *Index) Unmapped() int {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	return ix.unmapped
}

package transcript

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/4ltena/projstat/internal/config"
)

// MinMentions is the fewest times a project's path must appear in a transcript
// before Infer will consider attributing the session to it. A single mention is
// not a conversation about the project — it could be a passing reference to a
// sibling directory.
const MinMentions = 3

// InferMaxBytes caps how much of a transcript Infer will read. The median
// transcript that needs inference (cwd unresolved) is ~109 KB on a real
// machine; nothing that size needs this cap. It exists so a runaway file never
// gets pulled fully into memory just to guess at its project.
const InferMaxBytes = 8 << 20 // 8 MiB

// CountMentions counts how many times an absolute path appears in b as a path,
// not as a prefix of a longer name.
//
// A bare bytes.Count is wrong: with projects "web" and "web-app" configured,
// every mention of .../web-app/main.go would also score a point for "web". The
// character after the match must end the path segment.
func CountMentions(b []byte, abs string) int {
	if abs == "" {
		return 0
	}
	needle := []byte(abs)
	n := 0
	i := 0
	for {
		j := bytes.Index(b[i:], needle)
		if j < 0 {
			break
		}
		pos := i + j
		end := pos + len(needle)
		if end >= len(b) || !isPathContinuation(b[end]) {
			n++
		}
		i = end
	}
	return n
}

// isPathContinuation reports whether c could be part of the same path segment
// as the character before it — i.e. whether a match ending just before c is a
// prefix of a longer name rather than the whole path.
func isPathContinuation(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	case c == '-' || c == '_' || c == '.' || c == '~' || c == '+':
		return true
	default:
		return false
	}
}

// Infer picks the project a transcript worked on, for a session whose cwd
// resolves to no project.
//
// It returns the project's key and the number of mentions that won it, or
// ("", 0) when the evidence is too thin or too evenly split. Guessing wrong is
// worse than not guessing: a session filed under the wrong project sends the
// user to resume a conversation about something else.
func Infer(b []byte, root string, projects []config.Project) (string, int) {
	type score struct {
		key string
		n   int
	}
	var scores []score
	for _, p := range projects {
		abs := filepath.Join(root, filepath.FromSlash(p.Path))
		if n := CountMentions(b, abs); n > 0 {
			scores = append(scores, score{p.Path, n})
		}
	}
	if len(scores) == 0 {
		return "", 0
	}
	sort.Slice(scores, func(i, j int) bool { return scores[i].n > scores[j].n })

	top := scores[0]
	if top.n < MinMentions {
		return "", 0
	}
	if len(scores) > 1 && top.n < 2*scores[1].n {
		return "", 0
	}
	return top.key, top.n
}

// readCapped reads the whole file into memory, refusing anything past max
// bytes. It exists so inference — which needs a transcript's full text, not
// just its head — never pulls an outsized file into memory.
func readCapped(path string, max int64) ([]byte, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if fi.Size() > max {
		return nil, fmt.Errorf("%s: %d bytes exceeds the %d byte inference cap", path, fi.Size(), max)
	}
	return os.ReadFile(path)
}

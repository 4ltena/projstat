package transcript

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/4ltena/projstat/internal/config"
)

const (
	// MinMentions is the fewest times a project's path must appear in a
	// transcript before Infer will consider attributing the session to it. A
	// single mention is not a conversation about the project — it could be a
	// passing reference to a sibling directory.
	MinMentions = 3
	// InferShare is the fraction of the winner's mention count a project must
	// clear to also qualify. A conversation that touched two projects belongs
	// on both boards; one that merely name-dropped a third does not belong on
	// its board at all.
	InferShare = 0.25
	// InferMax bounds how many projects a single session can be filed under. A
	// session that swept every project in the tree ("summarize all of these")
	// would otherwise land on every card.
	InferMax = 3
)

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

// Infer returns every project the transcript worked on, best first.
//
// A project qualifies when it is mentioned at least MinMentions times and at
// least InferShare of the winner's count. A conversation that touched two
// projects belongs on both boards; one that merely name-dropped a third does
// not belong on its board at all.
//
// At most InferMax projects are returned. A session that swept every project
// in the tree ("summarize all of these") would otherwise land on every card.
func Infer(b []byte, root string, projects []config.Project) []string {
	type score struct {
		key string
		n   int
	}
	var scores []score
	for _, p := range projects {
		abs := filepath.Join(root, filepath.FromSlash(p.Path))
		if n := CountMentions(b, abs); n >= MinMentions {
			scores = append(scores, score{p.Path, n})
		}
	}
	if len(scores) == 0 {
		return nil
	}
	sort.Slice(scores, func(i, j int) bool { return scores[i].n > scores[j].n })

	winner := scores[0].n
	threshold := float64(winner) * InferShare
	var keys []string
	for _, sc := range scores {
		if float64(sc.n) < threshold {
			break
		}
		keys = append(keys, sc.key)
		if len(keys) >= InferMax {
			break
		}
	}
	return keys
}

// FollowRename maps a cwd whose directory no longer exists onto the configured
// project that carries its name.
//
// It returns "" unless all three hold: the cwd lies under root, the directory
// is gone from disk, and exactly one configured project has that base name. An
// ambiguous name is refused — following a rename into the wrong project is
// worse than leaving the session unmapped.
func FollowRename(cwd, root string, projects []config.Project) string {
	absCwd := filepath.Clean(cwd)
	absRoot := filepath.Clean(root)
	rel, err := filepath.Rel(absRoot, absCwd)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ""
	}
	if _, err := os.Stat(absCwd); err == nil {
		// Still there. Nothing was renamed.
		return ""
	}
	name := filepath.Base(absCwd)
	var match string
	for _, p := range projects {
		if filepath.Base(filepath.FromSlash(p.Path)) == name {
			if match != "" {
				return "" // ambiguous: two projects carry this name
			}
			match = p.Path
		}
	}
	return match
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

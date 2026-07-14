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

// isPathChar reports whether c can appear within a path token that Infer
// scans out of a transcript body — a path-segment character, or the slash
// that separates segments.
func isPathChar(c byte) bool {
	return c == '/' || isPathContinuation(c)
}

// extractMentions scans b for every token that begins with root+"/" and
// returns each one whole, path separators included. A token ends at the
// first byte that cannot continue a path — a space, a quote, a newline, and
// so on — matching the same end-of-segment rule CountMentions used to apply
// at a single path's boundary.
func extractMentions(b []byte, root string) []string {
	if root == "" {
		return nil
	}
	prefix := []byte(root + "/")
	var out []string
	i := 0
	for {
		j := bytes.Index(b[i:], prefix)
		if j < 0 {
			break
		}
		start := i + j
		end := start + len(prefix)
		for end < len(b) && isPathChar(b[end]) {
			end++
		}
		out = append(out, string(b[start:end]))
		i = end
	}
	return out
}

// mentionedProject resolves a path mentioned in a transcript body onto a
// configured project, the same way a session's cwd is resolved:
//
//  1. If the path lies inside a configured project, it counts for the
//     deepest such project — a mention of <root>/web-app/x must never score
//     for a project named "web".
//  2. Otherwise its ancestors are walked from the deepest up, and the first
//     ancestor whose base name uniquely names a configured project and does
//     not exist on disk (the FollowRename test) counts for that project —
//     the mention named the project's old, pre-reorganization location.
//  3. Otherwise the mention is ignored.
func mentionedProject(path, root string, projects []config.Project) string {
	best := ""
	bestLen := -1
	for _, p := range projects {
		abs := filepath.Join(root, filepath.FromSlash(p.Path))
		if path == abs || strings.HasPrefix(path, abs+string(filepath.Separator)) {
			if len(abs) > bestLen {
				bestLen = len(abs)
				best = p.Path
			}
		}
	}
	if best != "" {
		return best
	}
	return followMentionedRename(path, root, projects)
}

// followMentionedRename walks path's ancestors from the deepest up, looking
// for the first one FollowRename recognizes as a project's old location.
// FollowRename returning "" — because the ancestor still exists on disk, or
// its name is ambiguous, or it doesn't name any project — is not a final
// answer; it just means try the next ancestor up.
func followMentionedRename(path, root string, projects []config.Project) string {
	candidate := filepath.Clean(path)
	for {
		if got := FollowRename(candidate, root, projects); got != "" {
			return got
		}
		parent := filepath.Dir(candidate)
		if parent == candidate {
			return ""
		}
		rel, err := filepath.Rel(root, parent)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return ""
		}
		candidate = parent
	}
}

// Infer returns every project the transcript worked on, best first.
//
// A project qualifies when it is mentioned at least MinMentions times and at
// least InferShare of the winner's count. A conversation that touched two
// projects belongs on both boards; one that merely name-dropped a third does
// not belong on its board at all.
//
// A mention counts even when it names a project's pre-reorganization path:
// the same reorganization that moved a directory also froze its old path
// into every transcript written before the move, so scoring only current
// paths would erase that history from the project it belongs to. See
// mentionedProject.
//
// At most InferMax projects are returned. A session that swept every project
// in the tree ("summarize all of these") would otherwise land on every card.
func Infer(b []byte, root string, projects []config.Project) []string {
	type score struct {
		key string
		n   int
	}
	counts := make(map[string]int, len(projects))
	for _, tok := range extractMentions(b, root) {
		if key := mentionedProject(tok, root, projects); key != "" {
			counts[key]++
		}
	}
	var scores []score
	for _, p := range projects {
		if n := counts[p.Path]; n >= MinMentions {
			scores = append(scores, score{p.Path, n})
		}
	}
	if len(scores) == 0 {
		return nil
	}
	sort.SliceStable(scores, func(i, j int) bool { return scores[i].n > scores[j].n })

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

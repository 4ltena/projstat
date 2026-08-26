// Package currentdoc reads the "what is the state of this project" document a
// project keeps, and extracts the one thing a board needs from it: what is
// next.
//
// It never writes. The document belongs to the project and to whoever is
// working in it.
package currentdoc

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// MaxNextActionLines bounds what a card shows. A board row is not the place to
// reproduce a document.
const MaxNextActionLines = 3

var (
	// nextHeadingRe matches a "what's next" heading. It allows an optional
	// trailing parenthetical (Japanese or ASCII parens) after the keyword,
	// because the most common real-world form — "## 次にやること（再開時TODO）"
	// — carries one. Without the parenthetical allowance, an end-anchored
	// regex misses that form entirely: it is written by roughly two and a
	// half times as many projects as the bare "## 次にやること" form. The
	// group requires an actual bracket, so headings that merely start with
	// the keyword but continue as prose — "## Next.js の設定",
	// "## 次回読むファイル" — still correctly fail to match.
	nextHeadingRe   = regexp.MustCompile(`(?i)^#{1,6}\s*(次の作業|次にやること|次の一手|next steps?|next)\s*(?:[（(][^）)]*[）)])?\s*$`)
	verifyHeadingRe = regexp.MustCompile(`(?i)^#{1,6}\s*(検証|verification|verify)\s*$`)
	updatedRe       = regexp.MustCompile(`^[-*]?\s*(?:更新|Updated)\s*[:：]\s*(\d{4}-\d{2}-\d{2})`)
	emptyMarkers    = map[string]bool{
		"なし": true, "なし。": true, "none": true, "None": true, "-": true,
	}
)

// Doc is what one current-state document tells the board.
type Doc struct {
	Source          string   `json:"source,omitempty"` // path relative to the project
	NextAction      []string `json:"nextAction,omitempty"`
	UpdatedUnix     int64    `json:"updatedUnix,omitempty"`
	HasVerification bool     `json:"hasVerification,omitempty"`
}

// Parse reads a current-state document body. Source is left empty; Read fills
// it. Keeping the parsing free of I/O is what makes it table-testable.
func Parse(text string) Doc {
	var d Doc
	lines := strings.Split(text, "\n")

	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if m := updatedRe.FindStringSubmatch(line); m != nil && d.UpdatedUnix == 0 {
			if t, err := time.Parse("2006-01-02", m[1]); err == nil {
				d.UpdatedUnix = t.Unix()
			}
		}
		if verifyHeadingRe.MatchString(line) {
			d.HasVerification = true
		}
	}

	d.NextAction = nextActionSection(lines)
	if len(d.NextAction) == 0 {
		d.NextAction = leadingProse(lines)
	}
	return d
}

// nextActionSection collects the body under the "next" heading, stopping at the
// following heading.
func nextActionSection(lines []string) []string {
	var out []string
	inSection := false
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if nextHeadingRe.MatchString(line) {
			inSection = true
			continue
		}
		if !inSection {
			continue
		}
		if strings.HasPrefix(line, "#") {
			break
		}
		if line == "" || emptyMarkers[line] {
			continue
		}
		out = append(out, line)
		if len(out) == MaxNextActionLines {
			break
		}
	}
	return out
}

// leadingProse is the fallback for documents without a "next" heading: the
// first lines that are neither headings nor blank.
func leadingProse(lines []string) []string {
	var out []string
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") || emptyMarkers[line] {
			continue
		}
		out = append(out, line)
		if len(out) == MaxNextActionLines {
			break
		}
	}
	return out
}

// candidates are tried in order of how accurately each names what is next.
// CURRENT.md is written to be read at the start of the next session;
// HANDOFF.md is the older convention and is kept as a fallback.
var candidates = []string{
	"docs/superpowers/CURRENT.md",
	"docs/HANDOFF.md",
	"HANDOFF.md",
}

// Read returns the first current-state document a project has. A project
// without one yields the zero Doc, which is not an error: most projects on the
// board do not keep one.
func Read(absDir string) Doc {
	for _, rel := range candidates {
		p := filepath.Join(absDir, filepath.FromSlash(rel))
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		d := Parse(string(b))
		d.Source = rel
		if d.UpdatedUnix == 0 {
			if fi, err := os.Stat(p); err == nil {
				d.UpdatedUnix = fi.ModTime().Unix()
			}
		}
		return d
	}
	return Doc{}
}

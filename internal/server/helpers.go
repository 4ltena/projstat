package server

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/4ltena/projstat/internal/model"
	"github.com/4ltena/projstat/internal/scan"
)

func scanPkgCollect(abs string) model.Signals { return scan.Collect(abs) }

func head(s string, n int) string {
	if len(s) <= n {
		return s
	}
	// マルチバイト文字の途中で切らないよう、rune境界まで戻す
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func readFile(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}

// latestFile returns the lexicographically last *.md path in dir (filenames are
// date-prefixed, so lexical max == newest), or "" if none.
func latestFile(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	names := []string{}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
			names = append(names, e.Name())
		}
	}
	if len(names) == 0 {
		return ""
	}
	sort.Strings(names)
	return filepath.Join(dir, names[len(names)-1])
}

func joinNonEmpty(parts []string) string {
	out := []string{}
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, "\n\n---\n\n")
}

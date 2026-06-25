// Package enrich generates optional one-line LLM summaries via an external
// command, caching results keyed by an excerpt hash.
package enrich

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

type entry struct {
	Hash    string `json:"hash"`
	Summary string `json:"summary"`
}

type Enricher struct {
	cmdTemplate string
	cachePath   string
	cache       map[string]entry
}

// New returns an Enricher. An empty cmdTemplate disables summarization.
func New(cmdTemplate, cachePath string) *Enricher {
	return &Enricher{cmdTemplate: cmdTemplate, cachePath: cachePath, cache: map[string]entry{}}
}

// Load reads the cache file if present.
func (e *Enricher) Load() error {
	b, err := os.ReadFile(e.cachePath)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(b, &e.cache)
}

// Save writes the cache file, creating the parent directory if needed.
func (e *Enricher) Save() error {
	if err := os.MkdirAll(filepath.Dir(e.cachePath), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(e.cache, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(e.cachePath, b, 0o644)
}

func hash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:8])
}

// Summarize returns a cached summary when the excerpt hash matches, otherwise
// runs cmdTemplate (with {file} replaced by a temp file holding the excerpt).
// An empty template or any command error yields "".
func (e *Enricher) Summarize(key, excerpt string) string {
	if strings.TrimSpace(e.cmdTemplate) == "" || strings.TrimSpace(excerpt) == "" {
		return ""
	}
	h := hash(excerpt)
	if ent, ok := e.cache[key]; ok && ent.Hash == h {
		return ent.Summary
	}
	summary := e.run(excerpt)
	e.cache[key] = entry{Hash: h, Summary: summary}
	return summary
}

func (e *Enricher) run(excerpt string) string {
	tmp, err := os.CreateTemp("", "projstat-excerpt-*.md")
	if err != nil {
		return ""
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(excerpt); err != nil {
		tmp.Close()
		return ""
	}
	tmp.Close()

	cmdline := strings.ReplaceAll(e.cmdTemplate, "{file}", tmp.Name())
	name, args := shellArgs(runtime.GOOS, cmdline)
	out, err := exec.Command(name, args...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// shellArgs returns the shell command and args to run cmdline on the platform.
// summary_cmd is therefore interpreted by POSIX sh on Unix and cmd.exe on Windows.
func shellArgs(goos, cmdline string) (name string, args []string) {
	if goos == "windows" {
		return "cmd", []string{"/C", cmdline}
	}
	return "sh", []string{"-c", cmdline}
}

package scan

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/4ltena/projstat/internal/model"
)

var dateRe = regexp.MustCompile(`(\d{4}-\d{2}-\d{2})`)

// langMarkers maps a manifest/extension to a language label, checked in order.
var langMarkers = []struct{ file, lang string }{
	{"go.mod", "go"},
	{"package.json", "node"},
	{"Cargo.toml", "rust"},
	{"pyproject.toml", "python"},
	{"requirements.txt", "python"},
	{"pom.xml", "java"},
}

// Collect assembles all signals for a project at absDir.
func Collect(absDir string) model.Signals {
	var s model.Signals

	s.SpecCount, s.LatestSpec = countDatedMarkdown(filepath.Join(absDir, "docs/superpowers/specs"))
	s.PlanCount, s.LatestPlan = countDatedMarkdown(filepath.Join(absDir, "docs/superpowers/plans"))

	sddDir := filepath.Join(absDir, ".superpowers/sdd")
	if b, err := os.ReadFile(filepath.Join(sddDir, "progress.md")); err == nil {
		s.HasProgress = true
		p := ParseProgress(string(b))
		s.TasksTotal, s.TasksComplete = p.Total, p.Complete
		s.AllComplete, s.ReadyToMerge = p.AllComplete, p.ReadyToMerge
	}
	if _, err := os.Stat(filepath.Join(sddDir, "finalfix-report.md")); err == nil {
		s.HasFinalfix = true
	}

	g := GitSignals(absDir)
	s.IsGitRepo = g.IsRepo
	s.CommitCount = g.CommitCount
	s.LastCommitUnix = g.LastCommitUnix
	s.Branch = g.Branch
	s.Dirty = g.Dirty
	s.OnFeatureBranch = g.Branch != "" && g.Branch != "main" && g.Branch != "master"

	for _, m := range langMarkers {
		if _, err := os.Stat(filepath.Join(absDir, m.file)); err == nil {
			s.HasCode, s.Lang = true, m.lang
			break
		}
	}
	// マニフェストが無くても、トップレベルにソースファイルがあればコード持ちとみなす
	// （生の .js/.html、ブラウザ拡張の manifest.json 等。これが無いと既製の小ツールが
	//  「① アイデア」に誤分類される）。
	if !s.HasCode {
		if ok, lang := detectLooseCode(absDir); ok {
			s.HasCode, s.Lang = true, lang
		}
	}

	if b, err := os.ReadFile(filepath.Join(absDir, "README.md")); err == nil {
		s.HasReadme = true
		low := strings.ToLower(string(b))
		if strings.Contains(string(b), "完成") || strings.Contains(low, "done") ||
			strings.Contains(low, "complete") || strings.Contains(low, "released") {
			s.DoneKeyword = true
		}
	}

	// CLAUDE.md は、ユーザーがそのプロジェクト専用に Claude の指示を整備した印＝
	// 「意図的に立ち上げた実プロジェクト」の強いシグナル。確信度の底上げに使う。
	for _, name := range []string{"CLAUDE.md", "claude.md", "Claude.md"} {
		if _, err := os.Stat(filepath.Join(absDir, name)); err == nil {
			s.HasClaudeMd = true
			break
		}
	}

	s.LastActivityUnix = lastActivity(absDir, g.LastCommitUnix)
	return s
}

// extLang maps a source-file extension to a language label.
var extLang = map[string]string{
	".go": "go", ".js": "node", ".mjs": "node", ".cjs": "node", ".jsx": "node",
	".ts": "ts", ".tsx": "ts", ".py": "python", ".rb": "ruby", ".rs": "rust",
	".java": "java", ".kt": "kotlin", ".c": "c", ".h": "c", ".cpp": "cpp", ".cc": "cpp",
	".cs": "csharp", ".sln": "dotnet", ".slnx": "dotnet", ".csproj": "dotnet",
	".php": "php", ".swift": "swift", ".sh": "shell", ".bash": "shell",
	".zsh": "shell", ".html": "web", ".htm": "web", ".css": "web", ".vue": "vue",
	".svelte": "svelte",
}

// nonCodeDir lists immediate subdirectories that should not be treated as
// evidence of source code when scanning one level deep.
var nonCodeDir = map[string]bool{
	"docs": true, "doc": true, "node_modules": true, "vendor": true,
	"dist": true, "build": true, "deliverables": true, ".git": true,
}

// detectLooseCode looks for a recognizable source file (or a browser-extension
// manifest.json) without a build manifest. It scans absDir's top-level files
// first, then — if none match — descends one level into immediate
// subdirectories (skipping docs/build/etc.), so projects that keep their code
// under src/ or core/ are still recognized. Entries are read sorted, so the
// result is stable.
func detectLooseCode(absDir string) (bool, string) {
	if ok, lang := scanDirForSource(absDir); ok {
		return ok, lang
	}
	entries, err := os.ReadDir(absDir)
	if err != nil {
		return false, ""
	}
	for _, e := range entries {
		if !e.IsDir() || nonCodeDir[e.Name()] || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if ok, lang := scanDirForSource(filepath.Join(absDir, e.Name())); ok {
			return ok, lang
		}
	}
	return false, ""
}

// scanDirForSource reports the language of the first source file directly in dir.
func scanDirForSource(dir string) (bool, string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false, ""
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if name == "manifest.json" {
			return true, "web"
		}
		if lang, ok := extLang[strings.ToLower(filepath.Ext(name))]; ok {
			return true, lang
		}
	}
	return false, ""
}

// countDatedMarkdown counts *.md files in dir and returns the max embedded date.
func countDatedMarkdown(dir string) (int, string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, ""
	}
	count, latest := 0, ""
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		count++
		if m := dateRe.FindString(e.Name()); m != "" && m > latest {
			latest = m
		}
	}
	return count, latest
}

// lastActivity returns the most recent of the dir's mtime and the last commit.
func lastActivity(absDir string, lastCommitUnix int64) int64 {
	latest := lastCommitUnix
	if fi, err := os.Stat(absDir); err == nil {
		if u := fi.ModTime().Unix(); u > latest {
			latest = u
		}
	}
	return latest
}

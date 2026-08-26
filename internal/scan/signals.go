package scan

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/4ltena/projstat/internal/currentdoc"
	"github.com/4ltena/projstat/internal/model"
)

var dateRe = regexp.MustCompile(`(\d{4}-\d{2}-\d{2})`)

var (
	readmeStatusDoneRe         = regexp.MustCompile(`(?i)^(?:project\s+)?status\s*[:：-]\s*(?:done|complete|completed|released)(?:\s+v?\d[\w.-]*)?\s*[.!。]?$`)
	readmeHeadingDoneRe        = regexp.MustCompile(`(?i)^(?:project\s+)?(?:done|complete|completed|released)\s*[.!。]?$`)
	readmeProjectDoneRe        = regexp.MustCompile(`(?i)^project\s+(?:is\s+)?(?:done|complete|completed|released)\s*[.!。]?$`)
	readmeJapaneseDoneRe       = regexp.MustCompile(`^(?:プロジェクト(?:は|が)?\s*)?(?:完成(?:しました|済み|です)?|完了(?:しました|済み|です)?|リリース済み)[。.!]?$`)
	readmeJapaneseStatusDoneRe = regexp.MustCompile(`^(?:状態|ステータス)\s*[:：-]\s*(?:完成(?:済み)?|完了(?:済み)?|リリース済み)[。.!]?$`)
)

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
		s.Tasks, s.TasksTruncated = p.Tasks, p.TasksTruncated
		s.TasksSource = "progress"
	} else if tasks, truncated := newestPlanTasks(filepath.Join(absDir, "docs/superpowers/plans")); len(tasks) > 0 {
		// Secondary source only. Counts stay zero: a plan's checkboxes track
		// steps a worker ticks off as it goes, and feeding them into
		// TasksTotal/TasksComplete would move the classifier, which this
		// change must not do.
		s.Tasks = tasks
		s.TasksSource = "plan"
		s.TasksTruncated = truncated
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
	s.Ahead, s.Behind, s.HasUpstream = g.Ahead, g.Behind, g.HasUpstream
	s.DivergenceUnknown = g.DivergenceUnknown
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
		s.DoneKeyword = hasExplicitDoneMarker(string(b))
	}

	if d := currentdoc.Read(absDir); d.Source != "" {
		s.Doc = model.DocInfo{
			Source:          d.Source,
			NextAction:      d.NextAction,
			UpdatedUnix:     d.UpdatedUnix,
			HasVerification: d.HasVerification,
		}
	}

	s.LastActivityUnix = lastActivity(absDir, g.LastCommitUnix)
	return s
}

// hasExplicitDoneMarker deliberately ignores ordinary prose containing words
// such as "done" or "completed". Those words commonly occur in shell loops,
// workflow directory names, and instructions, none of which prove that the
// project itself is complete.
func hasExplicitDoneMarker(text string) bool {
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		isHeading := strings.HasPrefix(line, "#")
		heading := strings.TrimSpace(strings.TrimLeft(line, "#"))
		if readmeStatusDoneRe.MatchString(line) ||
			readmeProjectDoneRe.MatchString(line) ||
			readmeJapaneseDoneRe.MatchString(line) ||
			readmeJapaneseStatusDoneRe.MatchString(line) ||
			(isHeading && (readmeHeadingDoneRe.MatchString(heading) || readmeJapaneseDoneRe.MatchString(heading))) {
			return true
		}
	}
	return false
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

// newestPlanTasks reads task rows from the plan whose filename carries the
// latest date. Filenames are the only ordering a plan directory has.
func newestPlanTasks(dir string) ([]model.Task, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, false
	}
	newest, newestDate := "", ""
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		d := dateRe.FindString(e.Name())
		if d == "" || d < newestDate {
			continue
		}
		newest, newestDate = e.Name(), d
	}
	if newest == "" {
		return nil, false
	}
	b, err := os.ReadFile(filepath.Join(dir, newest))
	if err != nil {
		return nil, false
	}
	return ParsePlanTasks(string(b))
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

package config

import (
	"fmt"
	"os"
	pathpkg "path"
	"path/filepath"
	"sort"
	"strings"
)

// AuditStatus describes the mutually exclusive source of an effective project.
type AuditStatus string

const (
	AuditBoth           AuditStatus = "both"
	AuditDiscoveredOnly AuditStatus = "discovered_only"
	AuditConfiguredOnly AuditStatus = "configured_only"
)

// AuditWarning is a safe, relative diagnostic. Message never includes an
// absolute path or marker target. Fatal diagnostics reject normal startup;
// audit callers may still render the rest of the report before exiting 1.
type AuditWarning struct {
	Code    string `json:"code"`
	Path    string `json:"path,omitempty"`
	Message string `json:"message"`
	Fatal   bool   `json:"fatal,omitempty"`
}

func (w AuditWarning) String() string {
	if w.Path == "" {
		return w.Code + ": " + w.Message
	}
	return w.Code + " " + w.Path + ": " + w.Message
}

// AuditItem describes one effective project and its independent audit flags.
type AuditItem struct {
	Status           AuditStatus    `json:"status"`
	Path             string         `json:"path"`
	Exists           bool           `json:"exists"`
	Markers          []string       `json:"markers"`
	Parent           string         `json:"parent,omitempty"`
	Nested           bool           `json:"nested"`
	DuplicateMarkers bool           `json:"duplicate_markers"`
	Warnings         []AuditWarning `json:"warnings,omitempty"`
}

// AuditReport is the read-only project inventory used by the audit CLI.
type AuditReport struct {
	Items    []AuditItem    `json:"projects"`
	Warnings []AuditWarning `json:"warnings"`
}

// HasFatal reports whether normal startup must reject the inspected setup.
func (r AuditReport) HasFatal() bool {
	for _, warning := range r.Warnings {
		if warning.Fatal {
			return true
		}
	}
	for _, item := range r.Items {
		for _, warning := range item.Warnings {
			if warning.Fatal {
				return true
			}
		}
	}
	return false
}

// Inspect reads projects.toml, discovers marker-defined projects, and resolves
// the effective union from that one discovery snapshot. It never writes.
func Inspect(tomlPath, root string) (Config, AuditReport, error) {
	configured, loadErr := LoadFile(tomlPath)
	discovery := Discover(root)
	if loadErr != nil {
		// Discovery remains useful to the audit command even when TOML cannot be
		// parsed. Do not include the decoder's path-bearing error in JSON.
		configured = Config{Settings: defaults()}
		discovery.Warnings = append(discovery.Warnings, fatalWarning(
			"config_read_failed", filepath.Base(tomlPath), "projects.toml could not be read",
		))
	}
	cfg, report, resolveErr := Resolve(root, configured, discovery)
	if loadErr != nil {
		return cfg, report, fmt.Errorf("read projects.toml: %w", loadErr)
	}
	return cfg, report, resolveErr
}

// Resolve validates configured paths and combines them with one Discovery.
// Configured order is preserved; discovered-only projects are appended in
// lexicographic path order. The report is returned even when a fatal validation
// error makes the Config unsuitable for normal startup.
func Resolve(root string, configured Config, discovery Discovery) (Config, AuditReport, error) {
	effective := Config{Settings: configured.Settings}
	applyDefaults(&effective.Settings)
	report := AuditReport{Items: []AuditItem{}, Warnings: []AuditWarning{}}

	absRoot, err := filepath.Abs(root)
	if err != nil {
		report.Warnings = append(report.Warnings, fatalWarning("invalid_root", "", "scan root is invalid"))
		return effective, report, resolveError(report)
	}
	canonicalRoot := evalClean(absRoot)

	configuredByPath := make(map[string]Project, len(configured.Projects))
	configuredExists := make(map[string]bool, len(configured.Projects))
	configuredWarnings := make(map[string][]AuditWarning, len(configured.Projects))
	discoveredByPath := make(map[string]DiscoveredProject, len(discovery.Projects))
	canonicalOwner := map[string]string{}
	order := make([]string, 0, len(configured.Projects)+len(discovery.Projects))

	for i, raw := range configured.Projects {
		label := fmt.Sprintf("project[%d]", i)
		project, canonical, exists, warning, ok := validateConfiguredProject(absRoot, canonicalRoot, raw, label)
		if !ok {
			report.Warnings = append(report.Warnings, warning)
			continue
		}
		if _, duplicate := configuredByPath[project.Path]; duplicate {
			report.Warnings = append(report.Warnings, fatalWarning(
				"duplicate_config_path", label, "configured project normalizes to a duplicate path",
			))
			continue
		}
		if owner, duplicate := canonicalOwner[canonical]; duplicate && owner != project.Path {
			report.Warnings = append(report.Warnings, fatalWarning(
				"duplicate_canonical_path", label, "configured project resolves to an existing project path",
			))
			continue
		}
		canonicalOwner[canonical] = project.Path
		configuredByPath[project.Path] = project
		configuredExists[project.Path] = exists
		if warning.Code != "" {
			configuredWarnings[project.Path] = append(configuredWarnings[project.Path], warning)
		} else if !exists {
			configuredWarnings[project.Path] = append(configuredWarnings[project.Path], AuditWarning{
				Code: "missing_project", Path: project.Path, Message: "configured project directory does not exist",
			})
		}
		order = append(order, project.Path)
	}

	for _, found := range discovery.Projects {
		normalized, normalizeErr := normalizeProjectPath(found.Path)
		if normalizeErr != nil {
			report.Warnings = append(report.Warnings, fatalWarning(
				"invalid_discovered_path", "", "discovered project path is invalid",
			))
			continue
		}
		found.Path = normalized
		canonical, canonicalErr := resolvePathAllowMissing(filepath.Join(absRoot, filepath.FromSlash(found.Path)), 0)
		if canonicalErr != nil || canonical == canonicalRoot || !pathContains(canonicalRoot, canonical) {
			report.Warnings = append(report.Warnings, fatalWarning(
				"invalid_discovered_path", found.Path, "discovered project path does not resolve inside scan root",
			))
			continue
		}
		if owner, duplicate := canonicalOwner[canonical]; duplicate && owner != found.Path {
			report.Warnings = append(report.Warnings, fatalWarning(
				"duplicate_canonical_path", found.Path, "discovered project resolves to an existing project path",
			))
			continue
		}
		canonicalOwner[canonical] = found.Path
		discoveredByPath[found.Path] = found
	}

	discoveredOnly := make([]string, 0, len(discoveredByPath))
	for p := range discoveredByPath {
		if _, configured := configuredByPath[p]; !configured {
			discoveredOnly = append(discoveredOnly, p)
		}
	}
	sort.Strings(discoveredOnly)
	order = append(order, discoveredOnly...)

	markerWarnings, globalDiscoveryWarnings := distributeDiscoveryWarnings(discovery.Warnings, configuredByPath, discoveredByPath)
	report.Warnings = append(report.Warnings, globalDiscoveryWarnings...)
	for _, p := range order {
		configuredProject, isConfigured := configuredByPath[p]
		found, isDiscovered := discoveredByPath[p]
		project := configuredProject
		if !isConfigured {
			project = defaultProject(p)
		}
		effective.Projects = append(effective.Projects, project)

		status := AuditConfiguredOnly
		exists := configuredExists[p]
		if isDiscovered {
			exists = true
			if isConfigured {
				status = AuditBoth
			} else {
				status = AuditDiscoveredOnly
			}
		}
		warnings := append([]AuditWarning{}, configuredWarnings[p]...)
		warnings = append(warnings, markerWarnings[p]...)
		markers := append([]string{}, found.Markers...)
		if markers == nil {
			markers = []string{}
		}
		report.Items = append(report.Items, AuditItem{
			Status: status, Path: p, Exists: exists, Markers: markers,
			DuplicateMarkers: found.DuplicateMarkers, Warnings: warnings,
		})
	}

	setParents(report.Items)
	if report.HasFatal() {
		return effective, report, resolveError(report)
	}
	return effective, report, nil
}

func validateConfiguredProject(absRoot, canonicalRoot string, raw Project, label string) (Project, string, bool, AuditWarning, bool) {
	normalized, err := normalizeProjectPath(raw.Path)
	if err != nil {
		return Project{}, "", false, fatalWarning("invalid_project_path", label, err.Error()), false
	}
	raw.Path = normalized
	target := filepath.Join(absRoot, filepath.FromSlash(normalized))
	canonical, resolveErr := resolvePathAllowMissing(target, 0)
	if resolveErr != nil {
		return Project{}, "", false, fatalWarning("unresolvable_project_path", label, "project path symlinks could not be resolved"), false
	}
	if canonical == canonicalRoot {
		return Project{}, "", false, fatalWarning("invalid_project_path", label, "project path resolves to scan root"), false
	}
	if !pathContains(canonicalRoot, canonical) {
		return Project{}, "", false, fatalWarning("project_outside_root", label, "project path resolves outside scan root"), false
	}
	exists := false
	if info, statErr := os.Stat(target); statErr == nil {
		if !info.IsDir() {
			return Project{}, "", false, fatalWarning("project_not_directory", label, "configured project path is not a directory"), false
		}
		exists = true
	} else if !os.IsNotExist(statErr) {
		return raw, canonical, false, AuditWarning{
			Code: "unreadable_project", Path: raw.Path, Message: "configured project directory could not be read",
		}, true
	}
	return raw, canonical, exists, AuditWarning{}, true
}

func normalizeProjectPath(raw string) (string, error) {
	if raw == "" {
		return "", fmt.Errorf("project path is empty")
	}
	slash := strings.ReplaceAll(raw, `\`, "/")
	if slash == "." {
		return "", fmt.Errorf("project path cannot be scan root")
	}
	if pathpkg.IsAbs(slash) || filepath.IsAbs(filepath.FromSlash(raw)) || looksLikeVolumePath(slash) {
		return "", fmt.Errorf("project path must be relative")
	}
	for _, segment := range strings.Split(slash, "/") {
		if segment == ".." {
			return "", fmt.Errorf("project path contains a parent segment")
		}
	}
	normalized := pathpkg.Clean(slash)
	if normalized == "." || normalized == "" {
		return "", fmt.Errorf("project path cannot be scan root")
	}
	return normalized, nil
}

func looksLikeVolumePath(p string) bool {
	if strings.HasPrefix(p, "//") {
		return true
	}
	return len(p) >= 2 && ((p[0] >= 'a' && p[0] <= 'z') || (p[0] >= 'A' && p[0] <= 'Z')) && p[1] == ':'
}

// resolvePathAllowMissing resolves every symlink that exists in p, even when a
// symlink points at a target that has not been created yet. filepath.EvalSymlinks
// alone cannot do that: it stops at the missing target and can leave an
// outside-root link looking lexically inside the root.
func resolvePathAllowMissing(p string, depth int) (string, error) {
	if depth > 255 {
		return "", fmt.Errorf("too many symbolic links")
	}
	clean := filepath.Clean(p)
	if !filepath.IsAbs(clean) {
		return "", fmt.Errorf("path is not absolute")
	}
	volume := filepath.VolumeName(clean)
	rest := strings.TrimPrefix(clean, volume)
	current := volume + string(filepath.Separator)
	rest = strings.TrimLeft(rest, string(filepath.Separator))
	parts := strings.FieldsFunc(rest, func(r rune) bool { return r == rune(filepath.Separator) })

	for i, part := range parts {
		candidate := filepath.Join(current, part)
		info, err := os.Lstat(candidate)
		if err != nil {
			if os.IsNotExist(err) {
				return filepath.Clean(filepath.Join(current, filepath.Join(parts[i:]...))), nil
			}
			return "", err
		}
		if info.Mode()&os.ModeSymlink == 0 {
			current = candidate
			continue
		}
		target, err := os.Readlink(candidate)
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(current, target)
		}
		if i+1 < len(parts) {
			target = filepath.Join(target, filepath.Join(parts[i+1:]...))
		}
		return resolvePathAllowMissing(target, depth+1)
	}
	return filepath.Clean(current), nil
}

func defaultProject(p string) Project {
	parts := strings.Split(p, "/")
	category := ""
	if len(parts) > 1 {
		category = parts[0]
	}
	return Project{Path: p, Name: parts[len(parts)-1], Category: category}
}

func distributeDiscoveryWarnings(warnings []AuditWarning, configured map[string]Project, discovered map[string]DiscoveredProject) (map[string][]AuditWarning, []AuditWarning) {
	byProject := map[string][]AuditWarning{}
	global := []AuditWarning{}
	for _, warning := range warnings {
		if warning.Path == "" || warning.Code == "config_read_failed" {
			global = append(global, warning)
			continue
		}
		best := ""
		for p := range configured {
			if (warning.Path == p || strings.HasPrefix(warning.Path, p+"/")) && len(p) > len(best) {
				best = p
			}
		}
		for p := range discovered {
			if (warning.Path == p || strings.HasPrefix(warning.Path, p+"/")) && len(p) > len(best) {
				best = p
			}
		}
		if best == "" {
			global = append(global, warning)
			continue
		}
		byProject[best] = append(byProject[best], warning)
	}
	return byProject, global
}

func setParents(items []AuditItem) {
	for i := range items {
		best := ""
		for j := range items {
			if i == j || !strings.HasPrefix(items[i].Path, items[j].Path+"/") {
				continue
			}
			if len(items[j].Path) > len(best) {
				best = items[j].Path
			}
		}
		items[i].Parent = best
		items[i].Nested = best != ""
	}
}

func fatalWarning(code, path, message string) AuditWarning {
	return AuditWarning{Code: code, Path: path, Message: message, Fatal: true}
}

type projectValidationError struct {
	count int
}

func (e projectValidationError) Error() string {
	return fmt.Sprintf("project configuration has %d fatal diagnostic(s)", e.count)
}

func resolveError(report AuditReport) error {
	count := 0
	for _, warning := range report.Warnings {
		if warning.Fatal {
			count++
		}
	}
	for _, item := range report.Items {
		for _, warning := range item.Warnings {
			if warning.Fatal {
				count++
			}
		}
	}
	return projectValidationError{count: count}
}

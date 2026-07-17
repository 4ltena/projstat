package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestDiscoverRecursesKeepsParentsAndUsesOnlyFixedExclusions(t *testing.T) {
	root := t.TempDir()
	mkfile(t, filepath.Join(root, "AGENTS.md")) // scan root is not a project
	mkfile(t, filepath.Join(root, "parent", "CLAUDE.md"))
	mkfile(t, filepath.Join(root, "parent", "deep", "child", "aGeNtS.mD"))
	mkfile(t, filepath.Join(root, ".hidden-project", "CLAUDE.md"))
	mkfile(t, filepath.Join(root, "tools", "projstat", "AGENTS.md"))
	mkfile(t, filepath.Join(root, "manifest-only", "go.mod"))
	for excluded := range excludedDiscoveryDirs {
		mkfile(t, filepath.Join(root, excluded, "nested", "CLAUDE.md"))
	}

	got := Discover(root)
	paths := discoveredPaths(got)
	want := []string{".hidden-project", "parent", "parent/deep/child", "tools/projstat"}
	if !slices.Equal(paths, want) {
		t.Fatalf("Discover paths = %v, want %v", paths, want)
	}
	if got.Projects[1].Path != "parent" || got.Projects[2].Path != "parent/deep/child" {
		t.Fatalf("parent and nested child must both be retained: %+v", got.Projects)
	}
}

func TestDiscoverDeduplicatesMarkersInOneDirectory(t *testing.T) {
	root := t.TempDir()
	mkfile(t, filepath.Join(root, "project", "CLAUDE.md"))
	mkfile(t, filepath.Join(root, "project", "AGENTS.md"))

	got := Discover(root)
	if len(got.Projects) != 1 {
		t.Fatalf("projects = %+v, want one", got.Projects)
	}
	p := got.Projects[0]
	if !p.DuplicateMarkers || !slices.Equal(p.Markers, []string{"AGENTS.md", "CLAUDE.md"}) {
		t.Fatalf("marker diagnostics = %+v", p)
	}
}

func TestDiscoverReportsCaseVariantMarkerDuplicatesWhereSupported(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "project")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	mkfile(t, filepath.Join(dir, "CLAUDE.md"))
	second := filepath.Join(dir, "claude.MD")
	f, err := os.OpenFile(second, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if os.IsExist(err) {
		t.Skip("filesystem is case-insensitive")
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	got := Discover(root)
	if len(got.Projects) != 1 || !got.Projects[0].DuplicateMarkers || len(got.Projects[0].Markers) != 2 {
		t.Fatalf("case variants were not diagnosed: %+v", got.Projects)
	}
}

func TestDiscoverHandlesMarkerAndDirectorySymlinks(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	mkfile(t, filepath.Join(outside, "shared.md"))
	mkfile(t, filepath.Join(outside, "external-project", "AGENTS.md"))

	if err := os.MkdirAll(filepath.Join(root, "linked-marker"), 0o755); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, filepath.Join(outside, "shared.md"), filepath.Join(root, "linked-marker", "CLAUDE.md"))
	symlinkOrSkip(t, filepath.Join(outside, "external-project"), filepath.Join(root, "linked-directory"))

	got := Discover(root)
	if paths := discoveredPaths(got); !slices.Equal(paths, []string{"linked-marker"}) {
		t.Fatalf("Discover paths = %v, want only marker symlink project", paths)
	}
}

func TestDiscoverWarnsForBrokenAndNonregularMarkerSymlinks(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "broken"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "to-dir", "target"), 0o755); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, filepath.Join(root, "missing"), filepath.Join(root, "broken", "CLAUDE.md"))
	symlinkOrSkip(t, filepath.Join(root, "to-dir", "target"), filepath.Join(root, "to-dir", "AGENTS.md"))

	got := Discover(root)
	if len(got.Projects) != 0 {
		t.Fatalf("invalid marker links must not discover projects: %+v", got.Projects)
	}
	codes := warningCodes(got.Warnings)
	if !slices.Contains(codes, "broken_marker_link") || !slices.Contains(codes, "nonregular_marker_link") {
		t.Fatalf("warning codes = %v", codes)
	}
	for _, warning := range got.Warnings {
		if strings.Contains(warning.Message, root) {
			t.Fatalf("warning leaks an absolute path: %+v", warning)
		}
	}
}

func TestResolveBuildsUnionAndAuditMetadata(t *testing.T) {
	root := t.TempDir()
	mkfile(t, filepath.Join(root, "parent", "AGENTS.md"))
	mkfile(t, filepath.Join(root, "parent", "CLAUDE.md"))
	mkfile(t, filepath.Join(root, "parent", "child", "CLAUDE.md"))
	if err := os.MkdirAll(filepath.Join(root, "manual"), 0o755); err != nil {
		t.Fatal(err)
	}
	configured := Config{
		Settings: defaults(),
		Projects: []Project{
			{Path: "parent", Name: "custom parent", Category: "custom", StageOverride: "done"},
			{Path: "manual", Name: "manual name", Category: "manual category"},
		},
	}

	cfg, report, err := Resolve(root, configured, Discover(root))
	if err != nil {
		t.Fatal(err)
	}
	if got := projectPaths(cfg.Projects); !slices.Equal(got, []string{"parent", "manual", "parent/child"}) {
		t.Fatalf("effective order = %v", got)
	}
	if cfg.Projects[0].Name != "custom parent" || cfg.Projects[0].Category != "custom" || cfg.Projects[0].StageOverride != "done" {
		t.Fatalf("configured metadata was not preserved: %+v", cfg.Projects[0])
	}
	if child := cfg.Projects[2]; child.Name != "child" || child.Category != "parent" {
		t.Fatalf("discovered defaults = %+v", child)
	}

	items := auditItemsByPath(report)
	if items["parent"].Status != AuditBoth || !items["parent"].DuplicateMarkers {
		t.Fatalf("parent audit = %+v", items["parent"])
	}
	if items["manual"].Status != AuditConfiguredOnly || !items["manual"].Exists {
		t.Fatalf("manual audit = %+v", items["manual"])
	}
	child := items["parent/child"]
	if child.Status != AuditDiscoveredOnly || !child.Nested || child.Parent != "parent" {
		t.Fatalf("child audit = %+v", child)
	}
}

func TestResolveRejectsUnsafeConfiguredPaths(t *testing.T) {
	root := t.TempDir()
	cases := []string{"", ".", "../outside", "safe/../outside", filepath.Join(root, "absolute"), "C:/outside"}
	for _, projectPath := range cases {
		t.Run(strings.ReplaceAll(projectPath, "/", "_"), func(t *testing.T) {
			configured := Config{Settings: defaults(), Projects: []Project{{Path: projectPath}}}
			_, report, err := Resolve(root, configured, Discovery{})
			if err == nil || !report.HasFatal() {
				t.Fatalf("path %q: err=%v report=%+v", projectPath, err, report)
			}
		})
	}
}

func TestResolveRejectsSymlinkEscapeAndCanonicalAliases(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(outside, "project"), 0o755); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, outside, filepath.Join(root, "escape"))

	_, report, err := Resolve(root, Config{
		Settings: defaults(), Projects: []Project{{Path: "escape/project"}},
	}, Discovery{})
	if err == nil || !report.HasFatal() || !slices.Contains(warningCodes(report.Warnings), "project_outside_root") {
		t.Fatalf("symlink escape: err=%v report=%+v", err, report)
	}

	// A symlink whose outside target does not exist must not evade containment
	// merely because filepath.EvalSymlinks cannot finish resolving it.
	symlinkOrSkip(t, filepath.Join(outside, "not-created"), filepath.Join(root, "broken-escape"))
	_, report, err = Resolve(root, Config{
		Settings: defaults(), Projects: []Project{{Path: "broken-escape/project"}},
	}, Discovery{})
	if err == nil || !slices.Contains(warningCodes(report.Warnings), "project_outside_root") {
		t.Fatalf("broken symlink escape: err=%v report=%+v", err, report)
	}

	if err := os.MkdirAll(filepath.Join(root, "real"), 0o755); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, filepath.Join(root, "real"), filepath.Join(root, "alias"))
	_, report, err = Resolve(root, Config{
		Settings: defaults(), Projects: []Project{{Path: "real"}, {Path: "alias"}},
	}, Discovery{})
	if err == nil || !slices.Contains(warningCodes(report.Warnings), "duplicate_canonical_path") {
		t.Fatalf("canonical aliases: err=%v report=%+v", err, report)
	}
}

func TestResolveRejectsNormalizedDuplicateConfigPaths(t *testing.T) {
	root := t.TempDir()
	configured := Config{Settings: defaults(), Projects: []Project{{Path: "a//b"}, {Path: "a/b"}}}
	_, report, err := Resolve(root, configured, Discovery{})
	if err == nil || !slices.Contains(warningCodes(report.Warnings), "duplicate_config_path") {
		t.Fatalf("err=%v report=%+v", err, report)
	}
}

func TestResolveKeepsMissingConfiguredProjectWithWarning(t *testing.T) {
	root := t.TempDir()
	cfg, report, err := Resolve(root, Config{
		Settings: defaults(), Projects: []Project{{Path: "not-created", Name: "future"}},
	}, Discovery{})
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Projects) != 1 || cfg.Projects[0].Path != "not-created" {
		t.Fatalf("effective projects = %+v", cfg.Projects)
	}
	item := auditItemsByPath(report)["not-created"]
	if item.Exists || item.Status != AuditConfiguredOnly || !slices.Contains(warningCodes(item.Warnings), "missing_project") {
		t.Fatalf("missing audit = %+v", item)
	}
}

func TestInspectReportsBrokenConfigAndKeepsDiscoveryReport(t *testing.T) {
	root := t.TempDir()
	mkfile(t, filepath.Join(root, "detected", "AGENTS.md"))
	tomlPath := filepath.Join(root, "projects.toml")
	if err := os.WriteFile(tomlPath, []byte("[[project]\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, report, err := Inspect(tomlPath, root)
	if err == nil || !report.HasFatal() {
		t.Fatalf("err=%v report=%+v", err, report)
	}
	if got := projectPaths(cfg.Projects); !slices.Equal(got, []string{"detected"}) {
		t.Fatalf("discovery should remain inspectable: %v", got)
	}
	if !slices.Contains(warningCodes(report.Warnings), "config_read_failed") {
		t.Fatalf("report warnings = %+v", report.Warnings)
	}
}

func TestResolveRejectsFileAndAliasOfScanRoot(t *testing.T) {
	root := t.TempDir()
	mkfile(t, filepath.Join(root, "plain-file"))
	_, report, err := Resolve(root, Config{
		Settings: defaults(), Projects: []Project{{Path: "plain-file"}},
	}, Discovery{})
	if err == nil || !slices.Contains(warningCodes(report.Warnings), "project_not_directory") {
		t.Fatalf("file path: err=%v report=%+v", err, report)
	}

	symlinkOrSkip(t, root, filepath.Join(root, "root-alias"))
	_, report, err = Resolve(root, Config{
		Settings: defaults(), Projects: []Project{{Path: "root-alias"}},
	}, Discovery{})
	if err == nil || !slices.Contains(warningCodes(report.Warnings), "invalid_project_path") {
		t.Fatalf("root alias: err=%v report=%+v", err, report)
	}
}

func discoveredPaths(discovery Discovery) []string {
	out := make([]string, len(discovery.Projects))
	for i, p := range discovery.Projects {
		out[i] = p.Path
	}
	return out
}

func projectPaths(projects []Project) []string {
	out := make([]string, len(projects))
	for i, p := range projects {
		out[i] = p.Path
	}
	return out
}

func auditItemsByPath(report AuditReport) map[string]AuditItem {
	out := make(map[string]AuditItem, len(report.Items))
	for _, item := range report.Items {
		out[item.Path] = item
	}
	return out
}

func warningCodes(warnings []AuditWarning) []string {
	out := make([]string, len(warnings))
	for i, warning := range warnings {
		out[i] = warning.Code
	}
	return out
}

func symlinkOrSkip(t *testing.T, oldname, newname string) {
	t.Helper()
	if err := os.Symlink(oldname, newname); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
}

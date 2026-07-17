package config

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// excludedDiscoveryDirs is the complete, fixed discovery exclusion list.
// Hidden directories not listed here remain eligible project containers.
var excludedDiscoveryDirs = map[string]struct{}{
	".git":         {},
	".claude":      {},
	".codex":       {},
	".worktrees":   {},
	"node_modules": {},
	"vendor":       {},
	"dist":         {},
	"build":        {},
	"target":       {},
	".cache":       {},
	".venv":        {},
	"venv":         {},
}

// DiscoveredProject is one directory declared as a project by instruction
// marker files. Paths are slash-separated and relative to the scan root.
type DiscoveredProject struct {
	Path             string   `json:"path"`
	Markers          []string `json:"markers"`
	DuplicateMarkers bool     `json:"duplicate_markers"`
}

// Discovery contains the read-only result of walking a scan root.
type Discovery struct {
	Projects []DiscoveredProject `json:"projects"`
	Warnings []AuditWarning      `json:"warnings"`
}

// Discover recursively finds directories that directly contain CLAUDE.md or
// AGENTS.md. Marker matching is ASCII case-insensitive. Directory symlinks are
// never followed; marker symlinks are accepted only when they resolve to a
// regular file.
func Discover(root string) Discovery {
	out := Discovery{Projects: []DiscoveredProject{}, Warnings: []AuditWarning{}}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		out.Warnings = append(out.Warnings, fatalWarning("invalid_root", "", "scan root is invalid"))
		return out
	}
	walkRoot := absRoot
	if resolved, err := filepath.EvalSymlinks(absRoot); err == nil {
		walkRoot = resolved
	}
	info, err := os.Stat(walkRoot)
	if err != nil || !info.IsDir() {
		out.Warnings = append(out.Warnings, fatalWarning("unreadable_root", "", "scan root is not a readable directory"))
		return out
	}

	markersByDir := map[string][]string{}
	err = filepath.WalkDir(walkRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			rel := reportPath(walkRoot, p)
			out.Warnings = append(out.Warnings, AuditWarning{
				Code: "unreadable_path", Path: rel, Message: "path could not be read",
			})
			return nil
		}
		if p == walkRoot {
			return nil
		}
		if d.IsDir() {
			if _, excluded := excludedDiscoveryDirs[d.Name()]; excluded {
				return filepath.SkipDir
			}
			return nil
		}
		if !isInstructionMarker(d.Name()) {
			return nil
		}
		// The scan root is a container, never a discovered project.
		if filepath.Dir(p) == walkRoot {
			return nil
		}

		if d.Type()&os.ModeSymlink != 0 {
			linked, err := os.Stat(p)
			if err != nil {
				out.Warnings = append(out.Warnings, AuditWarning{
					Code: "broken_marker_link", Path: reportPath(walkRoot, p),
					Message: "marker symlink does not resolve to a regular file",
				})
				return nil
			}
			if !linked.Mode().IsRegular() {
				out.Warnings = append(out.Warnings, AuditWarning{
					Code: "nonregular_marker_link", Path: reportPath(walkRoot, p),
					Message: "marker symlink does not resolve to a regular file",
				})
				return nil
			}
		} else {
			markerInfo, err := d.Info()
			if err != nil {
				out.Warnings = append(out.Warnings, AuditWarning{
					Code: "unreadable_marker", Path: reportPath(walkRoot, p),
					Message: "marker metadata could not be read",
				})
				return nil
			}
			if !markerInfo.Mode().IsRegular() {
				return nil
			}
		}

		dir := reportPath(walkRoot, filepath.Dir(p))
		markersByDir[dir] = append(markersByDir[dir], d.Name())
		return nil
	})
	if err != nil {
		out.Warnings = append(out.Warnings, fatalWarning("walk_failed", "", "scan root could not be traversed"))
	}

	paths := make([]string, 0, len(markersByDir))
	for p := range markersByDir {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		markers := markersByDir[p]
		sort.Slice(markers, func(i, j int) bool {
			li, lj := strings.ToLower(markers[i]), strings.ToLower(markers[j])
			if li == lj {
				return markers[i] < markers[j]
			}
			return li < lj
		})
		out.Projects = append(out.Projects, DiscoveredProject{
			Path: p, Markers: markers, DuplicateMarkers: len(markers) > 1,
		})
	}
	return out
}

func isInstructionMarker(name string) bool {
	return equalFoldASCII(name, "CLAUDE.md") || equalFoldASCII(name, "AGENTS.md")
}

func equalFoldASCII(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range len(a) {
		ac, bc := a[i], b[i]
		if ac >= 'A' && ac <= 'Z' {
			ac += 'a' - 'A'
		}
		if bc >= 'A' && bc <= 'Z' {
			bc += 'a' - 'A'
		}
		if ac != bc {
			return false
		}
	}
	return true
}

func reportPath(root, p string) string {
	rel, err := filepath.Rel(root, p)
	if err != nil || rel == "." {
		return ""
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ""
	}
	return filepath.ToSlash(rel)
}

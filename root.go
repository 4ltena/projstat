package main

import "path/filepath"

// resolveRootChoice picks the scan root and reports whether it came from an
// explicit user setting (-root or PROJSTAT_ROOT) vs the build-layout heuristic.
// Precedence: -root > PROJSTAT_ROOT > (parent of exe dir, only when the exe dir
// is named "projstat") > cwd.
func resolveRootChoice(flagRoot, envRoot, exeDir, cwd string) (root string, explicit bool) {
	if flagRoot != "" {
		return flagRoot, true
	}
	if envRoot != "" {
		return envRoot, true
	}
	if filepath.Base(exeDir) == "projstat" {
		return filepath.Dir(exeDir), false
	}
	return cwd, false
}

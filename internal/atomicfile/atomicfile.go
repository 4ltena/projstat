// Package atomicfile writes a file so a reader never sees a half-written one.
//
// The pattern was already in hooks_cmd.go, wrapped in settings-file specific
// machinery. It lives here so the annotation store shares one implementation
// rather than growing a second.
package atomicfile

import (
	"os"
	"path/filepath"
)

// Write creates path's content in one step.
//
// The temp file is created in the target's own directory: rename is only
// atomic within a filesystem, and /tmp is frequently a different one.
//
// The mode is set explicitly rather than left to the umask, because these
// files hold what one user is working on.
func Write(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name) // no-op once the rename succeeded

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, mode); err != nil {
		return err
	}
	return os.Rename(name, path)
}

package plugins

import (
	"fmt"
	"os"
	"path/filepath"
)

// copyLink copies the symlink at path inside a plugin's folder (pointing at
// link, inside the folder) to target: as a copy of what it points to, since
// making a symlink on Windows needs Developer Mode or an administrator (and
// a junction, which doesn't, holds an absolute path that moving the copy
// into place would break). A link to a folder holding it is refused: its
// copy would hold itself, without end.
func copyLink(path, link, target string) error {
	resolved := filepath.Join(filepath.Dir(path), link)
	info, err := os.Stat(resolved)
	if err != nil {
		return err
	}
	if info.IsDir() {
		if r, err := filepath.Rel(resolved, path); err == nil && insideDir(resolved, r) {
			return fmt.Errorf("symlink %s points to a folder holding it (%s); replace it with a copy", path, link)
		}
		return copyTree(resolved, target)
	}
	b, err := os.ReadFile(resolved)
	if err != nil {
		return err
	}
	return os.WriteFile(target, b, info.Mode().Perm())
}

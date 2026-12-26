package plugins

import (
	"fmt"
	"os"
	"path/filepath"
)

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

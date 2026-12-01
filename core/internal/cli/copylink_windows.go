package cli

import "os"

// copyLink copies a symlink inside a plugin's folder (link, pointing at
// resolved) to target: as a copy of what it points to, since making a
// symlink on Windows needs Developer Mode or an administrator (and a
// junction, which doesn't, holds an absolute path that moving the copy
// into place would break).
func copyLink(_, resolved, target string) error {
	info, err := os.Stat(resolved)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return copyTree(resolved, target)
	}
	b, err := os.ReadFile(resolved)
	if err != nil {
		return err
	}
	return os.WriteFile(target, b, info.Mode().Perm())
}

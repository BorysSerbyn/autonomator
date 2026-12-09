//go:build !windows

package plugins

import "os"

// copyLink copies the symlink at path inside a plugin's folder (pointing at
// link, inside the folder) to target: as a symlink.
func copyLink(_, link, target string) error { return os.Symlink(link, target) }

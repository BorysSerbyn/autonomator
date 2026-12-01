//go:build !windows

package cli

import "os"

// copyLink copies a symlink inside a plugin's folder (link, pointing at
// resolved) to target: as a symlink.
func copyLink(link, _, target string) error { return os.Symlink(link, target) }

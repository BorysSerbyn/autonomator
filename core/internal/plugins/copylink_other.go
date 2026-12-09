//go:build !windows

package plugins

import "os"

func copyLink(_, link, target string) error { return os.Symlink(link, target) }

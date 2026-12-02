//go:build !windows

package engine

import "os"

// linkFolder leaves a link at former to the folder moved to own.
func linkFolder(own, former string) error { return os.Symlink(own, former) }

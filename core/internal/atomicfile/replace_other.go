//go:build !windows

package atomicfile

import "os"

// replace renames tmp over path, which readers with it open don't stop.
func replace(tmp, path string) error { return os.Rename(tmp, path) }

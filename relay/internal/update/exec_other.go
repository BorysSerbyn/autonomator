//go:build !linux

package update

import "os"

func execPath(f *os.File) (string, error) { return f.Name(), nil }

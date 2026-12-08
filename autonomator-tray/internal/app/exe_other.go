//go:build !windows

package app

import "io/fs"

// ExeSuffix ends the app's executables' names: nothing here.
const ExeSuffix = ""

// Runnable is whether the file at path (info) can be run: a file with an
// execute bit.
func Runnable(_ string, info fs.FileInfo) bool {
	return info.Mode().IsRegular() && info.Mode()&0o111 != 0
}

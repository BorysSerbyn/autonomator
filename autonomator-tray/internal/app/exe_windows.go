package app

import (
	"io/fs"
	"path/filepath"
	"strings"
)

// ExeSuffix ends the app's executables' names (autono.exe, autonomator-windows.exe).
const ExeSuffix = ".exe"

// Runnable is whether the file at path (info) can be run: a file ending in
// .exe, as Windows has no execute bit.
func Runnable(path string, info fs.FileInfo) bool {
	return info.Mode().IsRegular() && strings.EqualFold(filepath.Ext(path), ExeSuffix)
}

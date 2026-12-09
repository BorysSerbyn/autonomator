package app

import (
	"io/fs"
	"path/filepath"
	"strings"
)

const ExeSuffix = ".exe"

func Runnable(path string, info fs.FileInfo) bool {
	return info.Mode().IsRegular() && strings.EqualFold(filepath.Ext(path), ExeSuffix)
}

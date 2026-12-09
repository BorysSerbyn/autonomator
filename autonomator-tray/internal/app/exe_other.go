//go:build !windows

package app

import "io/fs"

const ExeSuffix = ""

func Runnable(_ string, info fs.FileInfo) bool {
	return info.Mode().IsRegular() && info.Mode()&0o111 != 0
}

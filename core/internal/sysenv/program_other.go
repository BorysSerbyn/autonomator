//go:build !linux

package sysenv

import "os"

func RunningProgram() (os.FileInfo, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return os.Stat(exe)
}

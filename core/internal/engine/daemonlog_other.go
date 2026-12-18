//go:build !darwin && !linux && !windows

package engine

import "time"

func daemonLogFile() (string, error) { return "", nil }

func systemLog(time.Time) (string, error) { return "", nil }

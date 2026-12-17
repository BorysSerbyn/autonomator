//go:build !darwin && !linux && !windows

package engine

import "time"

var DaemonLog = func(time.Time) (string, error) { return "", nil }

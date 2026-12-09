//go:build !darwin && !linux && !windows

package cli

import "time"

var schedulerLog = func(time.Time) (string, error) { return "", nil }

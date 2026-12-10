//go:build !darwin && !linux && !windows

package engine

import "time"

var SchedulerLog = func(time.Time) (string, error) { return "", nil }

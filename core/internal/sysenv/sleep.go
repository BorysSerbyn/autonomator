package sysenv

import (
	"context"
	"time"
)

const SleepGap = time.Minute

func SleptSince(t time.Time) time.Duration {
	now := time.Now()
	return now.Round(0).Sub(t.Round(0)) - now.Sub(t)
}

func Slept(t time.Time) bool { return SleptSince(t) >= SleepGap }

func Wait(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

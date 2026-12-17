package sysenv

import (
	"context"
	"time"
)

const SleepGap = time.Minute

func sleptSince(t time.Time) time.Duration {
	now := time.Now()
	return now.Round(0).Sub(t.Round(0)) - now.Sub(t)
}

func Slept(t time.Time) bool { return sleptSince(t) >= SleepGap }

func Wakes(ctx context.Context, every time.Duration, woke func(asleep time.Duration) error) error {
	for checked := time.Now(); Wait(ctx, every); checked = time.Now() {
		if asleep := sleptSince(checked); asleep >= SleepGap {
			if err := woke(asleep); err != nil {
				return err
			}
		}
	}
	return nil
}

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

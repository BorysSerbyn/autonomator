package sysenv

import (
	"context"
	"time"
)

const SleepGap = time.Minute

func sleptSince(t time.Time) time.Duration {
	return WallSince(t) - time.Since(t)
}

func WallSince(t time.Time) time.Duration { return time.Now().Round(0).Sub(t.Round(0)) }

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

func Every(ctx context.Context, period time.Duration, do func(at time.Time) error) error {
	for {
		at := time.Now().Round(0)
		if err := do(at); err != nil {
			return err
		}
		next := at.Truncate(period).Add(period)
		for now := at; now.Before(next) && !now.Before(at); now = time.Now().Round(0) {
			if !Wait(ctx, min(next.Sub(now), time.Second)) {
				return nil
			}
		}
	}
}

const awakePoll = 15 * time.Second

func UntilFullyAwake(ctx context.Context) bool {
	for !FullyAwake() {
		if !Wait(ctx, awakePoll) {
			return false
		}
	}
	return true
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

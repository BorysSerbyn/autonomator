package engine

import "time"

func FakeSleep(t interface{ Cleanup(func()) }) {
	orig := slept
	slept = func(time.Time) bool { return true }
	t.Cleanup(func() { slept = orig })
}

func (a *App) NotifyTurnedRed(now time.Time) { notifyTurnedRed(a, now) }

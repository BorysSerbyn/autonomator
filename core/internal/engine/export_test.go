package engine

import "time"

func FakeSleep(t interface{ Cleanup(func()) }) {
	orig := slept
	slept = func(time.Time) bool { return true }
	t.Cleanup(func() { slept = orig })
}

func FastPolls(t interface{ Cleanup(func()) }) {
	turn, stop := turnPoll, stopPoll
	turnPoll, stopPoll = time.Millisecond, time.Millisecond
	t.Cleanup(func() { turnPoll, stopPoll = turn, stop })
}

func StopPolls(t interface{ Cleanup(func()) }, every time.Duration) {
	was := stopPoll
	stopPoll = every
	t.Cleanup(func() { stopPoll = was })
}

func (a *App) NotifyTurnedRed(now time.Time) { notifyTurnedRed(a, now) }

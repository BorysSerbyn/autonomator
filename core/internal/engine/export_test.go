package engine

import "time"

func FakeSleep(t interface{ Cleanup(func()) }) {
	orig := slept
	slept = func(time.Time) bool { return true }
	t.Cleanup(func() { slept = orig })
}

func FastPolls(t interface{ Cleanup(func()) }) {
	was := turnPoll
	turnPoll = time.Millisecond
	t.Cleanup(func() { turnPoll = was })
}

func (a *App) LoadInstallations() { a.graph.load(a) }

func (a *App) Assess(x *Automation) Readiness {
	rd, _ := a.graph.assess(x.Name())
	return rd
}

package engine

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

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

func (a *App) LoadInstallations() { loaded(a) }

func (a *App) Assess(x *automationInstallation) readiness {
	rd, _ := a.graph.assess(x.Name())
	return rd
}

func (a *App) InstalledAutomation(name string) (*automationInstallation, error) {
	x, err := a.Installation(Hooks, name)
	if err != nil {
		return nil, err
	}
	return x.(*automationInstallation), nil
}

func (a *App) RunConfig(x *automationInstallation) (RunConfig, error) {
	return a.runConfig(x.Definition)
}

func (a *App) RunNow(x *automationInstallation, ev *occurrence.Observed, now time.Time) (occurrence.Actual, error) {
	return runNow(a, x.Definition, ev, now)
}

func MeasureUsage(t interface{ Cleanup(func()) }) {
	was := measureUsage
	measureUsage = func(ctx context.Context, a *App) (usage.Report, error) { return a.measuredUsage(ctx, time.Now()) }
	t.Cleanup(func() { measureUsage = was })
}

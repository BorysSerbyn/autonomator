package engine

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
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
	x, err := a.reading().find(Hooks, name)
	if err != nil {
		return nil, err
	}
	return x.(*automationInstallation), nil
}

func (a *App) RunConfig(x *automationInstallation) (RunConfig, error) {
	return a.reading().runConfig(x.Definition)
}

func (a *App) RunNow(x *automationInstallation, ev *occurrence.Observed, now time.Time) (occurrence.Actual, error) {
	return runNow(a, x.Definition, ev, now)
}

func MeasureUsage(t interface{ Cleanup(func()) }) {
	was := measureUsage
	measureUsage = func(ctx context.Context, a *App) (usage.Report, error) { return a.measuredUsage(ctx, time.Now()) }
	t.Cleanup(func() { measureUsage = was })
}

func (a *App) reading() *App {
	if a.files != nil {
		return a
	}
	b := &App{Layout: a.Layout, Plugins: plugins.New(a.Plugins.Secrets, a.Layout.Config(), a.Layout.Plugins(), a.Layout.Locks())}
	b.holdFiles()
	return b
}

func (a *App) TrustNow(name string) error {
	r, err := answered[TrustReview](a, &reviewAsked{a.reading().storeHaving(name).Name(), name})
	if err != nil {
		return err
	}
	return a.trustWith(map[string]trust.Approval{name: r.Approval})
}

func (a *App) TrustAs(approvals map[string]trust.Approval) error { return a.trustWith(approvals) }

func (a *App) FindStream(name string) (streams.Definition, error) {
	return a.reading().findStream(name)
}

func (a *App) NameTaken(name string) said.Text { return a.reading().nameTaken(name) }

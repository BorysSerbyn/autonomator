package engine

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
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

func ServeMCPAgainSoon(t interface{ Cleanup(func()) }) {
	was := serveMCPAgain
	serveMCPAgain = 20 * time.Millisecond
	t.Cleanup(func() { serveMCPAgain = was })
}

func (a *App) LoadInstallations() { loaded(a) }

func (a *App) Assess(x *automationDefinition) readiness {
	rd, _ := a.graph.assess(x.Name())
	return rd
}

func (a *App) InstalledAutomation(name string) (*automationDefinition, error) {
	x, err := a.find(Hooks, name)
	if err != nil {
		return nil, err
	}
	return x.(*automationDefinition), nil
}

func (a *App) RunConfig(x *automationDefinition) (RunConfig, error) {
	return x.Config, x.BadSetting
}

func (a *App) RunNow(x *automationDefinition, ev *occurrence.Observed, now time.Time) (occurrence.Actual, error) {
	return runNow(a, x.Definition, ev, now)
}

func MeasureUsage(t interface{ Cleanup(func()) }) {
	was := measureUsage
	measureUsage = func(ctx context.Context, a *App, asked usageAsked) (usage.Measured, error) {
		return a.measuredUsage(ctx, asked, time.Now())
	}
	t.Cleanup(func() { measureUsage = was })
}

func (o *CommandsOwn) app() *App {
	a := NewApp(o.Layout, o.secrets)
	a.hold(newGraph())
	_ = a.graph.settle(context.Background())
	return a
}

func (a *App) TrustNow(name string) error { return ownOf(a).TrustNow(name) }

func (o *CommandsOwn) TrustNow(name string) error {
	return o.trustOne(o.Layout.storeHaving(name), name)
}

func (o *CommandsOwn) trustOne(s Store, name string) error {
	r, err := answered[TrustReview](o.Client, &reviewAsked{s.Name(), name})
	if err != nil {
		return err
	}
	return o.TrustAs(map[string]trust.Approval{s.key(name): r.Approval})
}

func (o *CommandsOwn) TrustAs(approvals map[string]trust.Approval) error {
	return o.asks(&trusted{Approvals: approvals, At: time.Now()})
}

func (o *CommandsOwn) InstalledAutomation(name string) (*automationDefinition, error) {
	return o.app().InstalledAutomation(name)
}

func (a *App) FindStream(name string) (streams.Definition, error) {
	x, err := a.find(Streams, name)
	if err != nil {
		return streams.Definition{}, err
	}
	return x.(*streamDefinition).Definition, nil
}

func (o *CommandsOwn) FindStream(name string) (streams.Definition, error) {
	return o.app().FindStream(name)
}

func (o *CommandsOwn) NameTaken(name string) said.Text { return o.app().graph.nameTaken(Hooks, name) }

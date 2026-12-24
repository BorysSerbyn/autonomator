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

func FastPolls(t interface{ Cleanup(func()) }) {
	was := turnPoll
	turnPoll = time.Millisecond
	t.Cleanup(func() { turnPoll = was })
}

func ServeMCPAgainSoon(t interface{ Cleanup(func()) }) {
	was := mcpServedAgain
	mcpServedAgain = 20 * time.Millisecond
	t.Cleanup(func() { mcpServedAgain = was })
}

func (a *App) LoadInstallations() { loaded(a) }

func (a *App) Assess(x *automationDefinition) readiness {
	rd, _ := a.graph.assess(x.Name())
	return rd
}

func (a *App) InstalledAutomation(name string) (*automationDefinition, error) {
	x, err := a.reading().find(Hooks, name)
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
	measureUsage = func(ctx context.Context, a *App) (usage.Report, error) { return a.measuredUsage(ctx, time.Now()) }
	t.Cleanup(func() { measureUsage = was })
}

func (a *App) reading() *App {
	if a.graph != nil {
		return a
	}
	b, err := Load(a.Layout.Config(), a.Plugins.Secrets)
	if err != nil {
		panic(err)
	}
	b.hold(newGraph())
	_, _ = b.graph.takeIn(*b.Layout.readFor(takenIn{All: true}))
	return b
}

func (a *App) TrustNow(name string) error {
	r, err := answered[TrustReview](a, &reviewAsked{a.Layout.storeHaving(name).Name(), name})
	if err != nil {
		return err
	}
	return a.trustWith(map[string]trust.Approval{name: r.Approval})
}

func (a *App) TrustAs(approvals map[string]trust.Approval) error { return a.trustWith(approvals) }

func (a *App) FindStream(name string) (streams.Definition, error) {
	x, err := a.reading().find(Streams, name)
	if err != nil {
		return streams.Definition{}, err
	}
	return x.(*streamDefinition).Definition, nil
}

func (a *App) NameTaken(name string) said.Text { return a.reading().graph.nameTaken(name) }

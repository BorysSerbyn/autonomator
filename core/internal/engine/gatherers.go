package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type gatherer struct{ hook *Hook }

func (n *gatherer) Name() string           { return n.hook.Name }
func (*gatherer) Target() runstatus.Target { return runstatus.Target{Action: "show-app"} }
func (*gatherer) Below() []Node            { return nil }

func (n *gatherer) Problems() []problem.Problem {
	if run := n.hook.LastRun(); run != nil && run.Outcome == runstatus.OutcomeFailed {
		return []problem.Problem{{What: said.T("can't " + n.hook.Name + ": " + run.Reason), Severity: problem.Attention}}
	}
	return nil
}

func (n *gatherer) key() string    { return "gatherer:" + n.hook.Name }
func (n *gatherer) ownHook() *Hook { return n.hook }

func (top *appNode) gatheringHooks() []*Hook {
	var out []*Hook
	for _, n := range top.owned {
		if g, ok := n.(*gatherer); ok {
			out = append(out, g.hook)
		}
	}
	return out
}

type kindCheck struct {
	kind  string
	check func(ctx context.Context, a *App, n Node) error
	g     *graph
}

func (g *graph) gathering(l Layout, load func() error) *graph {
	checking := func(what string, every time.Duration, action Runner) *Hook {
		return newHook("check "+what, Trigger{Trigger: occurrence.Trigger{Schedule: occurrence.Schedule("@every " + every.String()), Staleness: every, Batch: true}}, action, false)
	}
	top := g.top()
	watching := watchingInstallations(l)
	top.streams = []streams.Run{watching}
	top.checkingPermissions = checking("permissions", time.Minute, checkingPermissions{g})
	top.owned = []hookOwner{
		&gatherer{newHook("read the installations", Trigger{On: &hooks.On{Stream: watching.Stream.Name}, Trigger: occurrence.Trigger{Staleness: dispatch.NeverStale, Batch: true}}, loading(load), false)},
		&gatherer{checking("sign-ins", time.Minute, &kindCheck{kind: SignIn{}.called(), check: gathered, g: g})},
		&gatherer{top.checkingPermissions},
		&gatherer{checking("MCP servers", 5*time.Minute, &kindCheck{kind: Plugin{}.called(), check: reachPlugin, g: g})},
		&gatherer{checking("the backend", time.Minute, &kindCheck{kind: appKey, check: readBackend, g: g})},
		&gatherer{checking("plan usage", 5*time.Minute, &kindCheck{kind: appKey, check: readUsage, g: g})},
		&gatherer{checking("the MCP connection", 5*time.Minute, &kindCheck{kind: mcpConnectionKey, check: connectMCP, g: g})},
	}
	return g
}

func gathered(ctx context.Context, a *App, n Node) error { return n.(object).gather(ctx, a) }

func (gt *kindCheck) Missed(*App, dispatch.Due, time.Duration) {}

func (gt *kindCheck) Run(ctx context.Context, a *App, _ dispatch.Due, _ func(runstatus.Run)) *runstatus.Run {
	started := time.Now()
	err := gt.gather(ctx, a)
	return new(runOutcome(started, time.Now(), nil, err))
}

func (gt *kindCheck) gather(ctx context.Context, a *App) error {
	a.forgetReadings()
	nodes := gt.g.of(gt.kind)
	slices.SortFunc(nodes, func(m, n Node) int { return strings.Compare(m.Name(), n.Name()) })
	couldnt := make([]string, len(nodes))
	var wg sync.WaitGroup
	for i, n := range nodes {
		wg.Go(func() {
			if err := gt.check(ctx, a, n); err != nil {
				couldnt[i] = strings.TrimPrefix(n.Name()+": ", ": ") + err.Error()
			}
		})
	}
	wg.Wait()
	if couldnt = slices.DeleteFunc(couldnt, func(s string) bool { return s == "" }); len(couldnt) > 0 {
		return errors.New(strings.Join(couldnt, "; "))
	}
	return nil
}

type checkingPermissions struct{ g *graph }

func (c checkingPermissions) Run(context.Context, *App, dispatch.Due, func(runstatus.Run)) *runstatus.Run {
	started := time.Now()
	c.g.checkPermissions()
	return new(runOutcome(started, time.Now(), nil, nil))
}

func (checkingPermissions) Missed(*App, dispatch.Due, time.Duration) {}

type loading func() error

func (l loading) Run(context.Context, *App, dispatch.Due, func(runstatus.Run)) *runstatus.Run {
	started := time.Now()
	err := l()
	return new(runOutcome(started, time.Now(), nil, err))
}

func (loading) Missed(*App, dispatch.Due, time.Duration) {}

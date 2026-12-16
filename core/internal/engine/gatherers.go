package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type gatherer struct {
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
	top.gatherers = []*Hook{
		newHook("read the installations", Trigger{On: &hooks.On{Stream: watching.Stream.Name}, Trigger: occurrence.Trigger{Staleness: dispatch.NeverStale, Batch: true}}, loading(load), false),
		checking("sign-ins", time.Minute, &gatherer{kind: SignIn{}.called(), check: gathered, g: g}),
		top.checkingPermissions,
		checking("MCP servers", 5*time.Minute, &gatherer{kind: Plugin{}.called(), check: reachPlugin, g: g}),
		checking("the backend", time.Minute, &gatherer{kind: appKey, check: readBackend, g: g}),
		checking("plan usage", 5*time.Minute, &gatherer{kind: appKey, check: readUsage, g: g}),
		checking("the MCP connection", 5*time.Minute, &gatherer{kind: mcpConnectionKey, check: connectMCP, g: g}),
	}
	return g
}

func gathered(ctx context.Context, a *App, n Node) error { return n.(object).gather(ctx, a) }

func (gt *gatherer) Missed(*App, dispatch.Due, time.Duration) {}

func (gt *gatherer) Run(ctx context.Context, a *App, _ dispatch.Due, _ func(runstatus.Run)) *runstatus.Run {
	started := time.Now()
	err := gt.gather(ctx, a)
	return new(runOutcome(started, time.Now(), nil, err))
}

func (gt *gatherer) gather(ctx context.Context, a *App) error {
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

package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type gatherer struct {
	kind  string
	check func(ctx context.Context, a *App, n Node) error
	ask   func(a *App) error
	g     *graph
}

func (g *graph) gathering() *graph {
	g.top().gatherers = daemonGatherers(g)
	return g
}

func daemonGatherers(g *graph) []*Hook {
	checking := func(what string, every time.Duration, gt *gatherer) *Hook {
		gt.g = g
		return newHook("check "+what, Trigger{Trigger: occurrence.Trigger{Schedule: occurrence.Schedule("@every " + every.String()), Staleness: every, Batch: true}}, gt, false)
	}
	return []*Hook{
		checking("sign-ins", time.Minute, &gatherer{kind: SignIn{}.called(), check: gathered}),
		checking("permissions", time.Minute, &gatherer{kind: Permission{}.called(), check: gathered, ask: func(a *App) error { return a.RecordPermissions(time.Now()) }}),
		checking("MCP servers", 5*time.Minute, &gatherer{kind: Plugin{}.called(), check: reachPlugin}),
		checking("the backend", time.Minute, &gatherer{kind: appKey, check: readBackend}),
		checking("plan usage", 5*time.Minute, &gatherer{kind: appKey, check: readUsage}),
	}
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
	if gt.ask != nil {
		if err := gt.ask(a); err != nil {
			return err
		}
	}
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

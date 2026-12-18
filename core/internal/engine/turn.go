package engine

import (
	"context"
	"errors"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
)

func takeTurn(ctx context.Context, a *App, x *Automation, dryRun bool, waiting func(reason string)) (release func(), err error) {
	steps, err := x.action.dependencies(a).meet(ctx, a, claim{by: x.Name(), holds: !dryRun}, func() (map[string]problem.Problem, error) { return a.blockingFor(x) })
	if err != nil {
		return nil, err
	}
	var unlocks []func()
	release = func() {
		for i := len(unlocks) - 1; i >= 0; i-- {
			unlocks[i]()
		}
	}
	said := "-"
	for _, step := range steps {
		for {
			unlock, err := step()
			if err == nil {
				unlocks = append(unlocks, unlock)
				break
			}
			var wait waitError
			if !errors.As(err, &wait) {
				release()
				return nil, err
			}
			if wait.reason != said {
				said = wait.reason
				waiting(wait.reason)
			}
			select {
			case <-ctx.Done():
				release()
				return nil, context.Cause(ctx)
			case <-time.After(turnPoll):
			}
		}
	}
	return release, nil
}

var ErrStopped = errors.New("stopped on request")

type blockingAsked struct{ Name string }

func (a *App) blockingFor(x *Automation) (map[string]problem.Problem, error) {
	return answered[map[string]problem.Problem](a, &blockingAsked{x.Name()})
}

func (q *blockingAsked) answer(_ context.Context, g *graph) (any, error) {
	a := g.current()
	x, err := a.Runnable(q.Name)
	if err != nil {
		return nil, err
	}
	out := map[string]problem.Problem{}
	for _, n := range x.action.dependencies(a).needs(a) {
		if p := g.blocking(n.Dependency); p != nil {
			out[objectKey(n.Dependency)] = *p
		}
	}
	return out, nil
}

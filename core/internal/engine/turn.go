package engine

import (
	"context"
	"errors"
	"time"
)

func takeTurn(ctx context.Context, a *App, x *Automation, dryRun bool, waiting func(reason string)) (release func(), err error) {
	var action []edge
	if n, err := a.graph.automationNamed(x.Name()); err == nil && n.def.Load() != nil {
		action = n.def.Load().action
	}
	steps, err := meet(ctx, a, needsOf(action), claim{by: x.Name(), holds: !dryRun})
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

package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
)

func lockStep(path string) turnStep {
	return func() (func(), *os.File, error) {
		f, err := filelock.Take(path, false)
		if errors.Is(err, filelock.ErrHeld) {
			return nil, nil, waitError{}
		}
		if err != nil {
			return nil, nil, err
		}
		return func() { filelock.Drop(f) }, f, nil
	}
}

func takeTurn(ctx context.Context, a *App, x *Automation, parallel, dryRun bool, waiting func(reason string)) (release func(), inherit []*os.File, err error) {
	met, err := x.action.dependencies(a).meet(ctx, a, claim{by: x.Name(), holds: !dryRun}, func() (map[string]problem.Problem, error) { return a.blockingFor(x) })
	if err != nil {
		return nil, nil, err
	}
	steps := append([]turnStep{lockStep(a.Layout.HookLock(x.Name()))}, met...)
	if !parallel {
		steps = append(steps, lockStep(a.Layout.RunQueueLock()))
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
			unlock, f, err := step()
			if err == nil {
				unlocks = append(unlocks, unlock)
				if f != nil {
					inherit = append(inherit, f)
				}
				break
			}
			var wait waitError
			if !errors.As(err, &wait) {
				release()
				return nil, nil, err
			}
			if wait.reason != said {
				said = wait.reason
				waiting(wait.reason)
			}
			select {
			case <-ctx.Done():
				release()
				return nil, nil, context.Cause(ctx)
			case <-time.After(turnPoll):
			}
		}
	}
	return release, inherit, nil
}

var ErrStopped = errors.New("stopped on request")

func (a *App) RequestStop(hook string, catchUp bool) error {
	req := a.stopRequest(hook, catchUp)
	if err := os.MkdirAll(filepath.Dir(req), 0o700); err != nil {
		return err
	}
	return os.WriteFile(req, []byte(time.Now().Format(time.RFC3339)), 0o600)
}

func (a *App) stopRequest(hook string, catchUp bool) string {
	if catchUp {
		return a.Layout.CatchUpStop(hook)
	}
	return a.Layout.StopRequest(hook)
}

var stopPoll = time.Second

func watchStop(ctx context.Context, path string, since time.Time) (context.Context, func()) {
	ctx, cancel := context.WithCancelCause(ctx)
	poll := stopPoll
	go func() {
		t := time.NewTicker(poll)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if fi, err := os.Stat(path); err == nil && !fi.ModTime().Before(since) {
					cancel(ErrStopped)
					return
				}
			}
		}
	}()
	return ctx, func() { cancel(nil) }
}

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
	for _, n := range x.action.dependencies(a).walk(a) {
		if p := g.blocking(n.Dependency); p != nil {
			out[objectKey(n.Dependency)] = *p
		}
	}
	return out, nil
}

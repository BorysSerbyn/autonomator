package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

const StartShows = 30 * time.Second

func (p *pipeline) runAsked(ctx context.Context, q RunAsked, log io.Writer) (*RunResult, error) {
	g := p.a.graph
	if _, err := g.owner(q.Name); err != nil {
		return nil, err
	}
	a := g.current()
	x, err := a.Runnable(q.Name)
	if err != nil {
		return nil, err
	}
	occ, err := a.RunNow(x, q.Event, time.Now())
	if err != nil {
		return nil, err
	}
	if err := a.CheckRun(x, q.DryRun); err != nil {
		return nil, err
	}
	if !q.Detach {
		ask := newRunAsk(ctx, q.DryRun, log)
		p.ask(x, occ, ask)
		return ask.wait(ctx)
	}
	ask := newRunAsk(p.ctx, q.DryRun, logWriter{x.Name()})
	p.ask(x, occ, ask)
	select {
	case <-ask.begun:
	case <-time.After(StartShows):
	case <-ctx.Done():
	}
	return nil, nil
}

const stopWait = time.Minute

func (p *pipeline) stopAsked(ctx context.Context, name string) (Stopped, error) {
	x, err := p.a.graph.automationNamed(name)
	if err != nil {
		return Stopped{}, err
	}
	asked := time.Now()
	waiting := p.drop(name, stoppedWhileWaiting) > 0
	loop := p.endCatchUp(name)
	running := x.hook.stop(ErrStopped)
	if !waiting && !running && loop == nil {
		return Stopped{}, errors.New(name + " isn't running")
	}
	ctx, cancel := context.WithTimeout(ctx, stopWait+p.stopGrace(name))
	defer cancel()
	x.hook.idle(ctx)
	if loop != nil {
		select {
		case <-loop.done:
		case <-ctx.Done():
		}
	}
	if ctx.Err() != nil {
		return Stopped{}, errors.New("asked the run to stop, but it hasn't ended")
	}
	if loop != nil {
		return Stopped{Outcome: runstatus.OutcomeStopped, Reason: "its catch-up stopped; the gaps it didn't run stay gaps"}, nil
	}
	if run := x.hook.LastRun(); run != nil && !cmp.Or(run.QueuedAt, &run.StartedAt).After(asked) {
		return Stopped{Outcome: run.Outcome, Reason: run.Reason}, nil
	}
	return Stopped{Outcome: runstatus.OutcomeStopped}, nil
}

func (p *pipeline) stopGrace(name string) time.Duration {
	if x, err := p.a.graph.current().Runnable(name); err == nil {
		return x.action.stopGrace()
	}
	return 0
}

var stoppedWhileWaiting = said.T("stopped on request (", said.Cmd("stop"), ") while waiting for its turn").String()

type catchUpLoop struct {
	cancel context.CancelCauseFunc
	done   chan struct{}
}

func (p *pipeline) catchUp(name string, backfill []time.Time) error {
	g := p.a.graph
	if _, err := g.owner(name); err != nil {
		return err
	}
	a := g.current()
	x, err := a.Runnable(name)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancelCause(p.ctx)
	loop := &catchUpLoop{cancel: cancel, done: make(chan struct{})}
	p.mu.Lock()
	busy := p.catchUps[name] != nil
	if !busy {
		p.catchUps[name] = loop
	}
	p.mu.Unlock()
	if busy {
		cancel(nil)
		return errCatchingUp(name)
	}
	if err := a.addBackfilled(x, backfill); err != nil {
		p.mu.Lock()
		delete(p.catchUps, name)
		p.mu.Unlock()
		cancel(nil)
		return err
	}
	go func() {
		defer close(loop.done)
		defer cancel(nil)
		_, _ = a.CatchUp(ctx, x, func(ctx context.Context, occ occurrence.Actual) error {
			ask := newRunAsk(ctx, false, logWriter{name})
			p.ask(x, occ, ask)
			_, err := ask.wait(ctx)
			return err
		})
		p.mu.Lock()
		delete(p.catchUps, name)
		p.mu.Unlock()
	}()
	return nil
}

func (p *pipeline) endCatchUp(name string) *catchUpLoop {
	p.mu.Lock()
	defer p.mu.Unlock()
	loop := p.catchUps[name]
	if loop != nil {
		loop.cancel(ErrStopped)
	}
	return loop
}

type act interface {
	act(ctx context.Context, d *daemon, log io.Writer) (any, error)
}

func acted[T any](ctx context.Context, a *App, x act, log io.Writer) (T, error) {
	var v T
	raw, err := a.request(ctx, x, log)
	if err != nil {
		return v, err
	}
	return v, json.Unmarshal(raw, &v)
}

type runAct RunAsked

func (x *runAct) act(ctx context.Context, d *daemon, log io.Writer) (any, error) {
	return d.pl.runAsked(ctx, RunAsked(*x), log)
}

func (a *App) RunByDaemon(ctx context.Context, q RunAsked, log io.Writer) (*RunResult, error) {
	res, err := acted[RunResult](ctx, a, (*runAct)(&q), log)
	if err != nil {
		return nil, err
	}
	return &res, nil
}

type stopAct struct{ Name string }

func (x *stopAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	return d.pl.stopAsked(ctx, x.Name)
}

func (a *App) Stop(ctx context.Context, name string) (Stopped, error) {
	return acted[Stopped](ctx, a, &stopAct{name}, io.Discard)
}

type catchUpAct struct {
	Name     string
	Backfill []time.Time
}

func (x *catchUpAct) act(_ context.Context, d *daemon, _ io.Writer) (any, error) {
	return nil, d.pl.catchUp(x.Name, x.Backfill)
}

func (a *App) StartCatchUp(ctx context.Context, name string, backfill []time.Time) error {
	_, err := acted[any](ctx, a, &catchUpAct{name, backfill}, io.Discard)
	return err
}

type permissionAct struct{ Name string }

func (x *permissionAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	return d.permissions.request(ctx, x.Name)
}

func (a *App) RequestPermission(ctx context.Context, name string) (PermissionRequestFacts, error) {
	return acted[PermissionRequestFacts](ctx, a, &permissionAct{name}, io.Discard)
}

func (a *App) OpenExternalApp(ctx context.Context, name string) error {
	_, err := answeredBy[bool](ctx, a, &appOpenAsked{Name: name})
	return err
}

type appOpenAsked struct{ Name string }

func (q *appOpenAsked) answer(ctx context.Context, g *graph) (any, error) {
	return true, g.current().openUnheld(ctx, q.Name)
}

func (a *App) openAppsOf(ctx context.Context, plugin string) error {
	if !needsApps(a, plugin) {
		return nil
	}
	_, err := answeredBy[bool](ctx, a, &pluginAppsAsked{Plugin: plugin})
	return err
}

type pluginAppsAsked struct{ Plugin string }

func (q *pluginAppsAsked) answer(ctx context.Context, g *graph) (any, error) {
	return true, g.current().openPluginApps(ctx, q.Plugin)
}

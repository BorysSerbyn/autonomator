package engine

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

type AppComponent interface {
	statustree.Node
	Flow() Flow
}

var (
	sensing     = Flow{In: In{Outside: true, State: true}, Out: Out{Memory: Direct}}
	controlling = Flow{In: In{State: true}, Out: Out{Memory: Direct}}
	actuating   = Flow{In: In{State: true}, Out: Out{Outside: Direct}}
	reporting   = Flow{In: In{Status: true}, Out: Out{Outside: Indirect, Memory: Indirect}}
)

type component struct{ hook *Hook }

func (c component) Name() string                { return c.hook.Name }
func (component) Below() []statustree.Node      { return nil }
func (component) Notifies() bool                { return false }
func (c component) Problems() []problem.Problem { return failedRun(c.hook, problem.Attention) }
func (c component) ownHooks() []*Hook           { return []*Hook{c.hook} }
func (component) belowTheApp()                  {}

type Sensor struct{ component }

func (s *Sensor) Key() string { return "sensor:" + s.Name() }
func (*Sensor) Flow() Flow    { return sensing }

func (*Sensor) delivery() Delivery { return Delivery{Staleness: dispatch.NeverStale, Batch: true} }

type Controller struct{ component }

func (c *Controller) Key() string { return "controller:" + c.Name() }
func (*Controller) Flow() Flow    { return controlling }

type Actuator struct{ component }

func (c *Actuator) Key() string { return "actuator:" + c.Name() }
func (*Actuator) Flow() Flow    { return actuating }

type Reporter struct {
	component
	every bool
}

func (r *Reporter) delivery() Delivery {
	return Delivery{Staleness: dispatch.NeverStale, Batch: true, Newest: !r.every}
}

func (r *Reporter) Key() string { return "reporter:" + r.Name() }
func (*Reporter) Flow() Flow    { return reporting }

type sense func(ctx context.Context, a *App, d dispatch.Due) ([]Mutation, error)

func (g *graph) sensor(name string, t Trigger, read sense) *Sensor {
	return &Sensor{component{newHook(name, t, func(ctx context.Context, d dispatch.Due, submit func(Changes) error) error {
		ms, err := read(ctx, g.app, d)
		return errors.Join(err, submit(Changes{Mutations: ms}))
	})}}
}

func (g *graph) runOwn(ctx context.Context, owner hookOwner, h *Hook, d dispatch.Due) (recorded bool, err error) {
	r := runOf(g, owner)
	err = r.ran(h.action()(ctx, d, r.submit))
	if recorded = r.submitted || err != nil || h.failed(); recorded {
		writeStatus(g.app, h.Name, taskOutcome(r.started, time.Now(), err))
	}
	return recorded, err
}

type componentRun struct {
	g         *graph
	flow      *Flow
	started   time.Time
	mu        sync.Mutex
	submitted bool
	broke     error
}

func runOf(g *graph, owner hookOwner) *componentRun {
	r := &componentRun{g: g, started: time.Now()}
	if c, ok := owner.(AppComponent); ok {
		f := c.Flow()
		r.flow = &f
	}
	return r
}

func (r *componentRun) submit(c Changes) error {
	if c.empty() {
		return nil
	}
	err := r.g.loop.submit(r.flow, c)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.submitted = r.submitted || err == nil
	if errors.Is(err, errBrokeItsFlow) {
		r.broke = errors.Join(r.broke, err)
	}
	return err
}

func (r *componentRun) ran(err error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return errors.Join(err, r.broke)
}

package engine

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type AppComponent interface {
	statustree.Node
	Flow() Flow
	ownHooks() []*Hook
}

var (
	sensing     = Flow{In: In{Outside: true, State: true}, Out: Out{State: Direct}}
	controlling = Flow{In: In{State: true}, Out: Out{State: Direct}}
	actuating   = Flow{In: In{State: true}, Out: Out{Outside: Direct}}
	reporting   = Flow{In: In{Status: true}, Out: Out{Outside: Indirect, State: Indirect}}
)

type component struct{ hook *Hook }

func (c component) Name() string           { return c.hook.Name }
func (component) Below() []statustree.Node { return nil }
func (component) Notifies() bool           { return false }
func (c component) Problems() []problem.Problem {
	return failedRun(c.hook, c.hook.Name, problem.Attention)
}
func (c component) ownHooks() []*Hook { return []*Hook{c.hook} }
func (component) belowTheApp()        {}

type Sensor struct{ component }

func (s *Sensor) Key() string { return "sensor:" + s.Name() }
func (*Sensor) Flow() Flow    { return sensing }

func (*Sensor) delivery() Delivery { return Delivery{Staleness: dispatch.NeverStale, Batch: true} }

type Controller struct{ component }

func (c *Controller) Key() string { return "controller:" + c.Name() }
func (*Controller) Flow() Flow    { return controlling }

type Actuator struct {
	component
	fix said.Text
}

func (c *Actuator) Key() string { return "actuator:" + c.Name() }

func (c *Actuator) Problems() []problem.Problem {
	out := failedRun(c.hook, c.Name(), problem.Error)
	for i := range out {
		out[i].Fix = c.fix
	}
	return out
}
func (*Actuator) Notifies() bool { return true }
func (*Actuator) Flow() Flow     { return actuating }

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

func (g *graph) sensor(name string, hears wakesSensor, read sense) *Sensor {
	return g.sensorActing(name, hears, func(ctx context.Context, d dispatch.Due, submit func(Changes) error) error {
		ms, err := read(ctx, g.app, d)
		return errors.Join(err, submit(Changes{Mutations: ms}))
	})
}

func (g *graph) sensorActing(name string, hears wakesSensor, act Action) *Sensor {
	return &Sensor{component{newHook(name, hears.sensorTrigger(), act)}}
}

func (g *graph) controller(name string, hears wakesController, decide Action) *Controller {
	return &Controller{component{newHook(name, hears.controllerTrigger(), decide)}}
}

func (g *graph) actuator(name string, hears stateChange, fix said.Text, act func(ctx context.Context, d dispatch.Due) error) *Actuator {
	return &Actuator{component{newHook(name, hears.Trigger, func(ctx context.Context, d dispatch.Due, _ func(Changes) error) error {
		return act(ctx, d)
	})}, fix}
}

func brought(a *Actuator) []statustree.Node {
	if a == nil {
		return nil
	}
	return []statustree.Node{a}
}

func (g *graph) runOwn(ctx context.Context, owner hookOwner, h *Hook, d dispatch.Due) (recorded bool, err error) {
	r := runOf(g, owner)
	err = r.ran(h.action()(ctx, d, r.submit))
	if recorded = r.submitted || err != nil || h.failed(); recorded {
		if err := g.loop.apply(&ranOwn{hook: h, run: taskOutcome(r.started, time.Now(), err)}); err != nil {
			logf("%s: its run can't be recorded: %v", h.Name, err)
		}
	}
	return recorded, err
}

type ranOwn struct {
	hook *Hook
	run  runstatus.Run
}

func (c *ranOwn) unchanged(*graph) bool {
	return !c.hook.failed() && c.run.Outcome != runstatus.OutcomeFailed
}

func (*ranOwn) changed(*graph) []statustree.Node { return nil }

func (c *ranOwn) apply(*graph) error {
	_, err := c.hook.file(history.Entry{Run: c.run})
	return err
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

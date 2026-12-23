package engine

import (
	"context"
	"errors"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type ControlLoopElement interface {
	hookOwner
	inAControlLoop()
}

type bringsElements interface {
	statustree.Node
	elements() []ControlLoopElement
}

type element struct{ ownsAHook }

func (element) inAControlLoop() {}

type Sensor struct{ element }

func (s *Sensor) Key() string { return "sensor:" + s.Name() }
func (*Sensor) Flow() Flow    { return sensing }

type Controller struct{ element }

func (c *Controller) Key() string { return "controller:" + c.Name() }
func (*Controller) Flow() Flow    { return controlling }

type Actuator struct {
	element
	fix said.Text
}

func (c *Actuator) Key() string { return "actuator:" + c.Name() }

func (c *Actuator) Verdict() statustree.Verdict {
	out := failedRun(c.hook, c.Name(), problem.Error)
	for i := range out {
		out[i].Fix = c.fix
	}
	return statustree.Verdict{Problems: out}
}
func (*Actuator) Notifies() bool { return true }
func (*Actuator) Flow() Flow     { return actuating }

type mutating func(ctx context.Context, a *App, d dispatch.Due) ([]Mutation, error)

func (g *graph) submitting(m mutating) Action {
	return func(ctx context.Context, d dispatch.Due, submit func(Changes) error) error {
		ms, err := m(ctx, g.app, d)
		return errors.Join(err, submit(Changes{Mutations: ms}))
	}
}

func (g *graph) sensor(name string, hears wake, read mutating) *Sensor {
	return &Sensor{element{ownsAHook{newHook(name, hears.of(name, sensing), g.submitting(read))}}}
}

func (g *graph) controller(name string, hears wake, decide mutating) *Controller {
	return &Controller{element{ownsAHook{newHook(name, hears.of(name, controlling), g.submitting(decide))}}}
}

func (g *graph) actuator(name string, hears wake, fix said.Text, act func(ctx context.Context, d dispatch.Due) error) *Actuator {
	return &Actuator{element{ownsAHook{newHook(name, hears.of(name, actuating), func(ctx context.Context, d dispatch.Due, _ func(Changes) error) error {
		return act(ctx, d)
	})}}, fix}
}

func brought(a *Actuator) []statustree.Node {
	if a == nil {
		return nil
	}
	return []statustree.Node{a}
}

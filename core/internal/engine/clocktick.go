package engine

import (
	"errors"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type clockTicked struct {
	State clock.State
	Marks map[string]clock.Marks
}

func (c *clockTicked) apply(g *graph) error {
	g.clock().state.Store(&c.State)
	var failed []error
	hooks := g.hooksNamed()
	for name, h := range hooks {
		if _, ticked := c.Marks[name]; !ticked {
			if was := h.marks.Load(); was != nil && (was.Expected != nil || was.Heard != nil) {
				failed = append(failed, g.markOn(h, name, was.Unexpected()))
			}
		}
	}
	for name, m := range c.Marks {
		failed = append(failed, g.markOn(hooks[name], name, m))
	}
	return errors.Join(failed...)
}

func (*clockTicked) bookkeeping() bool { return true }

type heardExpected struct {
	Name   string
	Expect occurrence.Expectation
	At     time.Time
}

func (c *heardExpected) apply(g *graph) error {
	h, err := g.hookNamed(c.Name)
	if err != nil {
		return err
	}
	if m, heard := clock.Heard(g.marks(h), c.Name, c.Expect, c.At); heard {
		return g.mark(c.Name, m)
	}
	return nil
}

func (*heardExpected) bookkeeping() bool { return true }

func (a *App) TickClock(hooks []clock.Hook, now time.Time) { a.graph.tick(hooks, now) }

func (g *graph) tick(hooks []clock.Hook, now time.Time) clock.Tick {
	named := g.hooksNamed()
	for i, c := range hooks {
		if h := named[c.Name]; h != nil {
			hooks[i].Marks, hooks[i].Newest = g.marks(h), h.LastRun()
		}
	}
	t := clock.Ticked(g.clock().ticked(), hooks, now)
	if err := g.loop.apply(&clockTicked{State: t.State, Marks: t.Marks}); err != nil {
		logf("the clock: %v", err)
	}
	for name, at := range t.CameDue {
		if err := g.loop.apply(&cameDue{Name: name, At: at}); err != nil {
			logf("%s: could not open the times it came due: %v", name, err)
		}
	}
	return t
}

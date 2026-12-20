package engine

import (
	"errors"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type clockTicked struct {
	State  clock.State
	Marks  map[string]clock.Marks
	marked []statustree.Node
}

func (c *clockTicked) changed(g *graph) []statustree.Node {
	out := []statustree.Node{g.clock()}
	for name := range c.Marks {
		out = append(out, automationKept(g, name)...)
	}
	return append(out, c.marked...)
}

func (c *clockTicked) apply(g *graph) error {
	g.clock().state.Store(&c.State)
	var failed []error
	for _, x := range allKept[*automation](g) {
		if was := x.heard.Load(); was != nil && (was.Expected != nil || was.Heard != nil) {
			if _, ticked := c.Marks[x.name]; !ticked {
				x.heard.Store(new(was.Unexpected()))
				c.marked = append(c.marked, x)
			}
		}
	}
	for name, m := range c.Marks {
		failed = append(failed, g.mark(name, m))
	}
	return errors.Join(failed...)
}

func (*clockTicked) bookkeeping() bool { return true }

type heardExpected struct {
	Name   string
	Expect occurrence.Expectation
	At     time.Time
	heard  bool
}

func (c *heardExpected) changed(g *graph) []statustree.Node {
	if c.heard {
		return automationKept(g, c.Name)
	}
	return nil
}

func (c *heardExpected) apply(g *graph) error {
	h, err := g.hookNamed(c.Name)
	if err != nil {
		return err
	}
	if m, heard := clock.Heard(g.marks(h), c.Name, c.Expect, c.At); heard {
		c.heard = true
		return g.mark(c.Name, m)
	}
	return nil
}

func (*heardExpected) bookkeeping() bool { return true }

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
	for name, at := range t.NotRun {
		if err := g.loop.apply(&gapsCameDue{Name: name, At: at}); err != nil {
			logf("%s: could not open the times it came due: %v", name, err)
		}
	}
	return t
}

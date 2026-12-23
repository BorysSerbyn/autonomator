package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type clockTicked struct {
	Hooks []clock.Hook
	At    time.Time
	tick  clock.Tick
}

func (c *clockTicked) apply(g *graph) (effect, error) {
	for i, h := range c.Hooks {
		if x := g.automation(h.Name); x != nil {
			c.Hooks[i].Marks = x.marked()
		}
	}
	n := g.clock()
	c.tick = clock.Ticked(n.ticked(), c.Hooks, c.At)
	n.state.Store(&c.tick.State)
	did := bookkeeping(n)
	for _, x := range allKept[*automation](g) {
		if x.mark(c.tick.Marks[x.name]) {
			did.nodes = append(did.nodes, x)
		}
	}
	return did, nil
}

type heardExpected struct {
	Name   string
	Expect occurrence.Expectation
	At     time.Time
}

func (c *heardExpected) apply(g *graph) (effect, error) {
	h, err := g.hookNamed(c.Name)
	if err != nil {
		return effect{}, err
	}
	m, heard := clock.Heard(g.marks(h), c.Name, c.Expect, c.At)
	n := g.automation(c.Name)
	if !heard || n == nil || !n.mark(m) {
		return effect{}, nil
	}
	return bookkeeping(n), nil
}

func (g *graph) tick(hooks []clock.Hook, now time.Time) clock.Tick {
	starting := g.clock().ticked().Ticked == nil
	for i, h := range hooks {
		hooks[i].Resumes = h.Trigger.FreshSince(now)
		if n := g.automation(h.Name); n != nil && starting {
			hooks[i].Resumes = n.resumes(h.Trigger.Schedule, now)
		}
	}
	c := &clockTicked{Hooks: hooks, At: now}
	if err := g.loop.apply(c); err != nil {
		logf("the clock: %v", err)
	}
	for name, at := range c.tick.NotRun {
		if err := g.loop.apply(&gapsCameDue{Name: name, At: at}); err != nil {
			logf("%s: could not open the times it came due: %v", name, err)
		}
	}
	return c.tick
}

func (n *automation) resumes(schedule occurrence.Schedule, now time.Time) time.Time {
	l := n.marked().Listening
	if l == nil || l.Schedule != schedule {
		return now
	}
	last, ok, err := n.hook.runs.NewestSince(l.Since, func(e history.Entry) bool { return e.Origin == occurrence.StoredClock && e.For != nil })
	if err != nil {
		logf("%s: its runs since %s can't all be read, for the times it missed: %v", n.name, l.Since.Format(time.RFC3339), err)
	}
	if !ok {
		return l.Since
	}
	return occurrence.Later(l.Since, *last.For)
}

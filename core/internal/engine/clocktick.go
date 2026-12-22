package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type clockTicked struct {
	State clock.State
	Marks map[string]clock.Marks
}

func (c *clockTicked) apply(g *graph) (effect, error) {
	did := bookkeeping(g.clock())
	g.clock().state.Store(&c.State)
	for _, x := range allKept[*automation](g) {
		if x.mark(c.Marks[x.name]) {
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
	named, was := g.hooksNamed(), g.clock().ticked()
	for i, c := range hooks {
		if h := named[c.Name]; h != nil {
			hooks[i].Marks = g.marks(h)
		}
		if n := g.automation(c.Name); n != nil && was.Ticked == nil {
			hooks[i].Resumes = n.resumes(c.Trigger.Schedule, now)
		}
	}
	t := clock.Ticked(was, hooks, now)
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

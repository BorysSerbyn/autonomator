package engine

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/passing"
)

func (g *graph) remembers(c *passing.Change) {
	_ = g.writer.apply(&changeOf[*appNode]{g.theApp(), func(n *appNode) error {
		return n.lastChanges.holds(passing.Last(n.lastChanges.Load().each(), passing.Within(n.leadsToTheStatus(), []*passing.Change{c})))
	}})
}

func (g *graph) partsOf(causes []*dispatch.Cause) []*passing.Change {
	changes := make([]*passing.Change, len(causes))
	for i, c := range causes {
		changes[i] = c.Is.(*passing.Change)
	}
	return passing.Within(g.theApp().leadsToTheStatus(), changes)
}

type changesTold struct {
	causes []*dispatch.Cause
	by     string
}

func (c *changesTold) apply(g *graph) error {
	last := g.theApp().lastChanges.Load().each()
	for _, cause := range c.causes {
		is := cause.Is.(*passing.Change)
		is.Tells(c.by)
		last = passing.Told(last, is, c.by)
	}
	return g.theApp().lastChanges.holds(last)
}

func (n *appNode) forgetsWhatsGone(context.Context, *App, tryAgain) (ownChange[*appNode], error) {
	if len(n.lastChanges.Load().each()) == 0 {
		return nil, nil
	}
	return func(n *appNode) error {
		return n.lastChanges.holds(passing.Within(n.leadsToTheStatus(), n.lastChanges.Load().each()))
	}, nil
}

func showTheLastChanges(a *App) task {
	return task{do: func(context.Context) error {
		a.graph.evaluating.shows(nil)
		return nil
	}}
}

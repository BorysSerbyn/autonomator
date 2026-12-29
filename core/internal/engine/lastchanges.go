package engine

import (
	"context"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/passing"
)

const aChangeIsOver = "a change is over"

func (n *appNode) onceOver() dispatch.Job {
	j, _ := n.rememberer.comesDue(changed(partOf(n.Key(), aChangeIsOver)))
	return j
}

func (n *appNode) remembersWhatsOver(context.Context, *App, tryAgain) (ownChange[*appNode], error) {
	anyOver := false
	n.g.writer.betweenChanges(func() { anyOver = n.g.underWay.AnyOver() })
	if !anyOver {
		return nil, nil
	}
	return func(n *appNode) error {
		were := n.lastChanges.Load().All()
		last := passing.Last(whatReachesThem(n.g.ends), slices.Concat(were, n.g.underWay.TakesOutWhatsOver()))
		if slices.Equal(last, were) {
			return nil
		}
		return n.lastChanges.holds(n.lastChanges.Load().Now(last))
	}, nil
}

func whatReachesThem(ends []end) (names []string) {
	for _, e := range ends {
		names = append(names, e.reached.Name())
	}
	return names
}

type changesTold struct {
	changes []*passing.Change
	by      string
}

func (c *changesTold) apply(g *graph) error {
	kept := &g.theApp().lastChanges
	each := kept.Load().All()
	for _, is := range c.changes {
		is.Tells(c.by)
	}
	if !slices.ContainsFunc(c.changes, func(is *passing.Change) bool { return slices.Contains(each, is) }) {
		return nil
	}
	return kept.holds(kept.Load().Now(each))
}

func showTheLastChanges(a *App) task {
	return task{do: func(context.Context) error {
		a.graph.evaluating.shows(nil)
		a.graph.lastChange.shows(a.graph.lastChangesMoved())
		return nil
	}}
}

func (g *graph) lastChangesMoved() time.Time { return g.theApp().lastChanges.Load().MovedAt() }

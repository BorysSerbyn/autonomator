package engine

import (
	"context"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/passing"
)

const aChangeIsOver = "a change is over"

func (n *appNode) remembersWhatsOver(context.Context, *App, tryAgain) (ownChange[*appNode], error) {
	if !n.g.loop.AnyOver() {
		return nil, nil
	}
	return func(n *appNode) error {
		were := n.lastChanges.Load().All()
		last := passing.Last(whatReachesThem(n.g.ends), slices.Concat(were, n.g.loop.TakesOutWhatsOver()))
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

func showTheLastChanges(a *App) toOutside {
	return doing(func(context.Context) error {
		a.graph.showsNext(askEvaluators)
		a.graph.showsNext(askLastChange)
		return nil
	})
}

func (g *graph) lastChangesMoved() (time.Time, error) {
	return g.theApp().lastChanges.Load().MovedAt(), nil
}

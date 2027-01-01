package engine

import (
	"context"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/passing"
)

const aChangeIsOver = "a change is over"

func (n *appNode) remembersWhatsOver(context.Context, *App, tryAgain) (ownChange[*appNode], error) {
	if !n.g.sequencer.AnyOver() {
		return nil, nil
	}
	return func(n *appNode) error {
		were := n.lastChanges.Load().All()
		last := passing.Last(whatReachesThem(n.g.ends), slices.Concat(were, n.g.sequencer.TakesOutWhatsOver()))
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

type lastChanged struct {
	Evaluated time.Time `json:"evaluated"`
	Jobs      int64     `json:"jobs"`
}

func (g *graph) changedLast() (lastChanged, error) {
	return lastChanged{g.theApp().lastChanges.Load().MovedAt(), g.jobChanges.Load()}, nil
}

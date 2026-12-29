package engine

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/passing"
)

func (n *appNode) keepsTheLastChanges(_ context.Context, _ *App, again tryAgain) (ownChange[*appNode], error) {
	var through []*passing.Change
	allThrough := false
	n.g.writer.betweenChanges(func() {
		allThrough = n.g.disp.AtRest(dispatch.Showing)
		through = passing.Within(n.leadsToTheStatus(), n.g.onTheirWay.Leave(allThrough))
	})
	if !allThrough {
		again(evaluatorsShownEvery)
	}
	if len(through) == 0 {
		return nil, nil
	}
	return func(n *appNode) error {
		return n.lastChanges.holds(passing.Last(n.lastChanges.Load().each(), through))
	}, nil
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
		a.graph.lastChange.shows(a.graph.theApp().lastChangeBegan())
		return nil
	}}
}

func (n *appNode) lastChangeBegan() (at time.Time) {
	if each := n.lastChanges.Load().each(); len(each) > 0 {
		at = each[len(each)-1].Began
	}
	return at
}

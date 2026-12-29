package engine

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/passing"
)

func (n *appNode) keepsTheLastChanges(context.Context, *App, tryAgain) (ownChange[*appNode], error) {
	var through []*passing.Change
	n.g.writer.betweenChanges(func() {
		through = n.g.onTheirWay.Leave(n.g.disp.AtRest(dispatch.Showing))
	})
	if len(through) == 0 {
		return nil, nil
	}
	return func(n *appNode) error {
		return n.lastChanges.holds(passing.Last(evaluating.TreeOf(n.watched), n.lastChanges.Load().each(), through))
	}, nil
}

func showTheLastChanges(a *App) task {
	return task{do: func(context.Context) error {
		a.graph.evaluating.shows(nil)
		return nil
	}}
}

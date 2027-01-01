package engine

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
)

func (g *graph) goalOf[V any](of thing, what string, works evaluating.Function[V], goal *namedValue[V]) fromStateChange {
	out := g.evaluator(of, what, works)
	g.controller(of, does("decide for "+calledByKey(of.Key())+" "+what).shortly("decide "+what), func(context.Context, *App, tryAgain) (ownChange[thing], error) {
		is, _, known := out.Last()
		if !known || sameValue(goal.Load(), &is) {
			return nil, nil
		}
		return func(thing) error { return goal.holds(is) }, nil
	}, outputOf(out))
	return fromStateChange{part: goal.told.piece, of: of.Key()}
}

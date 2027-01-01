package engine

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
)

func (g *graph) goalOf[N thing, V any](of N, what string, works evaluating.Function[V], goal func(N) *namedValue[V]) fromStateChange {
	out := g.evaluator(of, what, works)
	g.controller(of, does("decide for "+calledByKey(of.Key())+" "+what).shortly("decide "+what), func(context.Context, *App, tryAgain) (ownChange[N], error) {
		is, _, known := out.Last()
		if !known || sameValue(goal(of).Load(), &is) {
			return nil, nil
		}
		return func(n N) error { return goal(n).holds(is) }, nil
	}, outputOf(out))
	return fromStateChange{part: goal(of).told.piece, of: of.Key()}
}

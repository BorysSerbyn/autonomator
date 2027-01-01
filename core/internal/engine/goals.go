package engine

import (
	"context"
	"errors"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
)

var errGoalUnknown = errors.New("it couldn't be worked out, and the log says why")

func (g *graph) goalOf[N thing, V any](of N, what string, works evaluating.Function[V], goal func(N) *namedValue[V]) *Controller {
	out := g.evaluator(of, what, works)
	return g.controller(of, does("decide for "+calledByKey(of.Key())+" "+what).shortly("decide "+what), func(context.Context, *App, tryAgain) (ownChange[N], error) {
		is, _, known := out.Last()
		switch {
		case !known:
			return nil, errGoalUnknown
		case sameValue(goal(of).Load(), &is):
			return nil, nil
		}
		return func(n N) error { return goal(n).holds(is) }, nil
	}, outputOf(out))
}

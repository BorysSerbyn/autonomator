package engine

import (
	"context"
	"errors"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
)

var errGoalUnknown = errors.New("it couldn't be worked out, and the log says why")

func (g *graph) goalOf[N thing, V any](of N, what string, works evaluating.Function[V], goal func(N) *state.NamedValue[V]) *Controller {
	out := g.evaluator(of, what, works)
	return g.controller(of, does("decide for "+calledByKey(of.Key())+" "+what).shortly("decide "+what), func(context.Context, *App, tryAgain) (ownChange[N], error) {
		is, _, known := out.Last()
		switch {
		case !known:
			return nil, errGoalUnknown
		case state.Same(goal(of).Load(), &is):
			return nil, nil
		}
		return func(w state.Write, n N) error { return goal(n).Holds(w, is) }, nil
	}, outputOf(out))
}

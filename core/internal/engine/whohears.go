package engine

import (
	"context"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
)

type whoHears struct {
	of   evaluating.Heard
	by   []evaluating.Listener
	step int
}

func (h whoHears) isSo() bool { return h.of.Step() == h.step && slices.Equal(h.of.HeardBy(), h.by) }

func (g *graph) whoHearsWhat() []whoHears {
	var all []whoHears
	at := map[evaluating.Heard]int{}
	for h := range g.evaluated {
		at[h.puts] = len(all)
		all = append(all, whoHears{of: h.puts, step: -1})
	}
	listens := func(by Hook) {
		for _, to := range by.listensTo() {
			if i, there := at[to]; there && !slices.Contains(all[i].by, evaluating.Listener(by)) {
				all[i].by = append(all[i].by, by)
			}
		}
	}
	for h := range g.evaluated {
		listens(h.hook)
	}
	for _, h := range g.theApp().reporters {
		listens(h)
	}
	var stepOf func(i int) int
	stepOf = func(i int) int {
		if h := &all[i]; h.step < 0 {
			h.step = 0
			for _, in := range h.of.Inputs() {
				if below, there := at[in.Output]; there {
					h.step = max(h.step, stepOf(below)+1)
				}
			}
		}
		return all[i].step
	}
	for i := range all {
		stepOf(i)
	}
	return all
}

func (g *graph) evaluated(yield func(evaluates) bool) {
	for _, n := range all[thing](g) {
		for _, e := range n.tendedBy().each {
			if !yield(e) {
				return
			}
		}
	}
}

func (n *appNode) subscribesEvaluators(context.Context, *App, tryAgain) (ownChange[*appNode], error) {
	if !n.isShown() {
		return nil, nil
	}
	should := slices.DeleteFunc(n.g.whoHearsWhat(), whoHears.isSo)
	if len(should) == 0 {
		return nil, nil
	}
	return func(n *appNode) error {
		var came newcomers
		for _, h := range should {
			h.of.IsAtStep(h.step)
			for _, l := range h.of.Subscribes(h.by) {
				came.hooks = append(came.hooks, l.(Hook))
			}
		}
		return n.came.holds(came)
	}, nil
}

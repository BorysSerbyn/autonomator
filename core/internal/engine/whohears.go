package engine

import (
	"context"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
)

type wiredAs struct {
	of evaluating.Heard
	is evaluating.Wiring
}

func (g *graph) wiring() []wiredAs {
	all := make([]wiredAs, 0, len(g.exists.All())*4)
	at := make(map[evaluating.Heard]int, cap(all))
	for n, e := range g.evaluated {
		w := wiredAs{of: e.puts, is: evaluating.Wiring{Along: n.tendedBy().lines.Load()}}
		if was := e.puts.Wired(); was.Along == w.is.Along {
			w.is.Hears = was.Hears
		} else {
			w.is.Hears = e.puts.Inputs()
		}
		at[e.puts] = len(all)
		all = append(all, w)
	}
	heard := func(to evaluating.Heard, by Hook) {
		if i, there := at[to]; there {
			all[i].is.HeardBy = append(all[i].is.HeardBy, by)
		}
	}
	for _, e := range g.evaluated {
		for _, in := range all[at[e.puts]].is.Hears {
			heard(in.Output, e.hook)
		}
	}
	for _, h := range g.theApp().reporters {
		for _, to := range h.listensTo() {
			heard(to, h)
		}
	}
	var stepOf func(i int) int
	stepOf = func(i int) int {
		if w := &all[i]; w.is.Step == 0 {
			w.is.Step = 1
			for _, in := range w.is.Hears {
				if below, there := at[in.Output]; there {
					w.is.Step = max(w.is.Step, stepOf(below)+1)
				}
			}
		}
		return all[i].is.Step
	}
	for i := range all {
		stepOf(i)
	}
	return all
}

func (g *graph) evaluated(yield func(thing, evaluates) bool) {
	for _, n := range all[thing](g) {
		for _, e := range n.tendedBy().each {
			if !yield(n, e) {
				return
			}
		}
	}
}

func (n *appNode) subscribesEvaluators(context.Context, *App, tryAgain) (ownChange[*appNode], error) {
	if !n.isShown() {
		return nil, nil
	}
	should := slices.DeleteFunc(n.g.wiring(), func(w wiredAs) bool { return w.of.Wired().Same(w.is) })
	if len(should) == 0 {
		return nil, nil
	}
	return func(n *appNode) error {
		var came newcomers
		for _, w := range should {
			for _, l := range w.of.Wires(w.is) {
				came.hooks = append(came.hooks, l.(Hook))
			}
		}
		return n.came.holds(came)
	}, nil
}

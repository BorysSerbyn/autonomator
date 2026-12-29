package engine

import (
	"context"
	"maps"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
)

type wiredAs struct {
	by Hook
	of evaluating.Heard
	is evaluating.Wiring
}

func (g *graph) wiring() []wiredAs {
	wired := make([]wiredAs, 0, len(g.exists.All())*4)
	at := make(map[evaluating.Heard]int, cap(wired))
	for n, e := range g.evaluated {
		w := wiredAs{by: e.hook, of: e.puts, is: evaluating.Wiring{Along: n.along()}}
		if was := e.puts.Wired(); was.Along == w.is.Along {
			w.is.Hears = was.Hears
		} else {
			w.is.Hears = inputsNow(e.hook)
		}
		at[e.puts] = len(wired)
		wired = append(wired, w)
	}
	heard := func(to evaluating.Heard, by Hook) {
		if i, there := at[to]; there {
			wired[i].is.HeardBy = append(wired[i].is.HeardBy, by)
		}
	}
	for _, e := range g.evaluated {
		for _, in := range wired[at[e.puts]].is.Hears {
			heard(in.Output, e.hook)
		}
	}
	for n := range all[thing](g) {
		for _, h := range n.tendedBy().reporters {
			for _, to := range h.listensTo() {
				heard(to, h)
			}
		}
	}
	var stepOf func(i int) int
	stepOf = func(i int) int {
		if w := &wired[i]; w.is.Step == 0 {
			w.is.Step = 1
			for _, in := range w.is.Hears {
				if below, there := at[in.Output]; there {
					w.is.Step = max(w.is.Step, stepOf(below)+1)
				}
			}
		}
		return wired[i].is.Step
	}
	for i := range wired {
		stepOf(i)
	}
	return wired
}

func inputsNow(e *Evaluator) []evaluating.Trigger {
	are := evaluating.Now(e.triggers)
	inputs := make([]evaluating.Trigger, len(are))
	for i, in := range are {
		inputs[i] = in.Trigger
	}
	return inputs
}

func (g *graph) evaluated(yield func(thing, evaluates) bool) {
	for n := range all[thing](g) {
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
	all, was := n.g.wiring(), n.tells.Load()
	should := slices.DeleteFunc(slices.Clone(all), func(w wiredAs) bool { return w.of.Wired().Same(w.is) })
	noneLeft := was != nil && was.each == len(all)
	if len(should) == 0 && noneLeft {
		return nil, nil
	}
	return func(n *appNode) error {
		now := tellsEvaluators{each: len(all)}
		if noneLeft && !slices.ContainsFunc(should, wiredAs.hearsNewState) {
			now.of = was.of
		} else {
			now.of = whoHearsState(all)
		}
		for _, w := range should {
			if w.of.Wired().Step == 0 {
				now.newcomers = append(now.newcomers, w.by)
			}
			for _, l := range w.of.Wires(w.is) {
				now.newcomers = append(now.newcomers, l.(Hook))
			}
		}
		now.status = evaluating.TreeOf(n.watched)
		return n.tells.holds(now)
	}, nil
}

func (n *appNode) leadsToTheStatus() evaluating.Tree {
	if wired := n.tells.Load(); wired != nil {
		return wired.status
	}
	return evaluating.TreeOf(n.watched)
}

func (w wiredAs) hearsNewState() bool {
	return !maps.Equal(piecesOf(w.of.Wired().Hears), piecesOf(w.is.Hears))
}

func piecesOf(hears []evaluating.Trigger) map[string]bool {
	pieces := map[string]bool{}
	for _, in := range hears {
		if in.Output == nil {
			pieces[in.Piece] = true
		}
	}
	return pieces
}

func whoHearsState(all []wiredAs) map[string][]Hook {
	of := make(map[string][]Hook, len(all)*2)
	for _, w := range all {
		for piece := range piecesOf(w.is.Hears) {
			of[piece] = append(of[piece], w.by)
		}
	}
	return of
}

package engine

import (
	"cmp"
	"encoding/json"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/passing"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func (g *graph) evaluatorsFacts() *EvaluatorsFacts {
	facts := &EvaluatorsFacts{LastTick: theLastTick}
	for _, e := range g.ends {
		is := EndFacts{Word: e.word, Shows: e.shows.Name(), Reached: e.reached.Name()}
		if e.shown != nil {
			is.Shown, _ = json.Marshal(e.shown())
		}
		facts.Ends = append(facts.Ends, is)
	}
	for e := range g.Evaluated {
		is := EvaluatorFacts{Name: e.Puts.Name(), Of: e.Of.Key(), Step: e.Step(), Health: healthOf(e.Last())}
		is.State, is.Outputs = e.Hears()
		for _, h := range e.Tells() {
			is.Tells = append(is.Tells, h.Name())
		}
		facts.Each = append(facts.Each, is)
	}
	slices.SortFunc(facts.Each, func(a, b EvaluatorFacts) int {
		return cmp.Or(cmp.Compare(a.Step, b.Step), cmp.Compare(a.Name, b.Name))
	})
	for _, c := range slices.Backward(g.theApp().LastChanges().All()) {
		facts.Changes = append(facts.Changes, changeFacts(c, g.ends))
	}
	return facts
}

func changeFacts(c *passing.Change, ends []end) ChangeFacts {
	is := ChangeFacts{Began: c.Began, State: c.Of}
	if !c.Because.IsZero() {
		is.Because = &c.Because
	}
	for _, e := range ends {
		if c.Reaches(e.reached.Name()) {
			is.Reached = append(is.Reached, e.word)
		}
	}
	ranLater := map[string]bool{}
	for _, r := range slices.Backward(c.Ran) {
		if !ranLater[r.Evaluator] {
			ranLater[r.Evaluator] = true
			is.Ran = append(is.Ran, RanFacts{Evaluator: r.Evaluator, After: r.At.Sub(c.Began), New: r.Moved, Health: runstatus.Health(r.Is)})
		}
	}
	slices.Reverse(is.Ran)
	return is
}

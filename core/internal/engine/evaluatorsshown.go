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
	for n, e := range g.evaluated {
		is := EvaluatorFacts{Name: e.puts.Name(), Of: n.Key(), Step: g.sequencer.Step(e.hook), Health: e.health()}
		for _, t := range g.sequencer.WhatGoesInto(e.puts.Name()) {
			if t.From == stateChanges {
				is.State = append(is.State, t.What)
			} else {
				is.Outputs = append(is.Outputs, t.From)
			}
		}
		for _, h := range g.toldOf(e.puts.Name()) {
			is.Tells = append(is.Tells, h.Name())
		}
		facts.Each = append(facts.Each, is)
	}
	slices.SortFunc(facts.Each, func(a, b EvaluatorFacts) int {
		return cmp.Or(cmp.Compare(a.Step, b.Step), cmp.Compare(a.Name, b.Name))
	})
	for _, c := range slices.Backward(g.theApp().lastChanges.Load().All()) {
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
			is.Ran = append(is.Ran, RanFacts{Evaluator: r.Evaluator, After: r.At.Sub(c.Began), New: r.Moved, Health: runstatus.Health(r.Health)})
		}
	}
	slices.Reverse(is.Ran)
	return is
}

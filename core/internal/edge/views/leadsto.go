package views

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
)

type leadsTo map[string]bool

func whatLeadsTo(end string, facts *engine.EvaluatorsFacts) leadsTo {
	each := map[string]*engine.EvaluatorFacts{}
	for i := range facts.Each {
		each[facts.Each[i].Name] = &facts.Each[i]
	}
	led := leadsTo{}
	var takesIn func(name string)
	takesIn = func(name string) {
		e := each[name]
		if e == nil || led[name] {
			return
		}
		led[name] = true
		for _, piece := range e.State {
			led[piece] = true
		}
		for _, heard := range e.Outputs {
			takesIn(heard)
		}
	}
	for _, e := range facts.Ends {
		if e.Word == end {
			takesIn(e.Shows)
		}
	}
	return led
}

func (led leadsTo) partOf(c engine.ChangeFacts) (part engine.ChangeFacts, cameIn bool) {
	part = c
	part.State = slices.DeleteFunc(slices.Clone(c.State), func(piece string) bool { return !led[piece] })
	part.Ran = slices.DeleteFunc(slices.Clone(c.Ran), func(r engine.RanFacts) bool { return !led[r.Evaluator] })
	whatChangedIsGone := len(c.State) > 0 && len(part.State) == 0
	return part, len(part.Ran) > 0 && !whatChangedIsGone
}

func reaches(c engine.ChangeFacts, end engine.EndFacts) bool {
	return slices.ContainsFunc(c.Ran, func(r engine.RanFacts) bool { return r.New && r.Evaluator == end.Reached })
}

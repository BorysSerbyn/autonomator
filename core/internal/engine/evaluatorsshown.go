package engine

import (
	"cmp"
	"encoding/json"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/passing"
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
		w := e.puts.Wired()
		is := EvaluatorFacts{Name: e.puts.Name(), Of: n.Key(), Step: w.Step, Health: e.health()}
		for _, t := range w.Hears {
			if t.Output != nil {
				is.Outputs = append(is.Outputs, t.Name())
			} else if !slices.Contains(is.State, t.Piece) {
				is.State = append(is.State, t.Piece)
			}
		}
		for _, l := range w.HeardBy {
			if _, evaluates := l.(*Evaluator); !evaluates {
				is.Tells = append(is.Tells, l.Name())
			}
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
			is.Ran = append(is.Ran, RanFacts{Evaluator: r.Evaluator, After: r.At.Sub(c.Began), New: r.Moved, Health: r.Health})
		}
	}
	slices.Reverse(is.Ran)
	return is
}

const evaluatorsShownEvery = 200 * time.Millisecond

func (g *graph) evaluatedNow() (*pushedStatus, error) {
	is, known := &pushedStatus{}, false
	g.writer.betweenChanges(func() {
		is.watched, is.at, known = g.theApp().watched.Last()
		is.evaluators = g.evaluatorsFacts()
	})
	if known {
		return is, nil
	}
	var err error
	is.watched, err = g.statusNow()
	return is, err
}

func asksFor(d runstatus.Detail) string {
	if d == runstatus.DetailEvaluators {
		return askEvaluators
	}
	return askWatch
}

func (g *graph) followedAt(d runstatus.Detail) *followed[*pushedStatus, StatusQuery, *encodedStatus] {
	if d == runstatus.DetailEvaluators {
		return g.evaluating
	}
	return g.watching
}

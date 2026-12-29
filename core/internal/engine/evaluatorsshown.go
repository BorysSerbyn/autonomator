package engine

import (
	"cmp"
	"encoding/json"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/passing"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func listenerFacts(name string, to []evaluating.Trigger) ListenerFacts {
	l := ListenerFacts{Name: name}
	for _, t := range to {
		if t.Output != nil {
			l.Outputs = append(l.Outputs, t.Name())
		} else if !slices.Contains(l.State, t.Piece) {
			l.State = append(l.State, t.Piece)
		}
	}
	return l
}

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
		facts.Each = append(facts.Each, EvaluatorFacts{listenerFacts(e.puts.Name(), w.Hears), n.Key(), w.Step, e.health()})
	}
	slices.SortFunc(facts.Each, func(a, b EvaluatorFacts) int {
		return cmp.Or(cmp.Compare(a.Step, b.Step), cmp.Compare(a.Name, b.Name))
	})
	for _, n := range all[thing](g) {
		for _, r := range n.tendedBy().reporters {
			var to []evaluating.Trigger
			for _, out := range r.listensTo() {
				to = append(to, evaluating.Trigger{Output: out})
			}
			facts.Reporters = append(facts.Reporters, listenerFacts(r.Name(), to))
		}
	}
	for _, c := range slices.Backward(g.theApp().lastChanges.Load().All()) {
		facts.Changes = append(facts.Changes, changeFacts(c))
	}
	return facts
}

func changeFacts(c *passing.Change) ChangeFacts {
	is := ChangeFacts{Began: c.Began, State: c.Of, Told: c.Told}
	if !c.Because.IsZero() {
		is.Because = &c.Because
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

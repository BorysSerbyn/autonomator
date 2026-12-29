package engine

import (
	"cmp"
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
	tree := g.theApp().leadsToTheStatus()
	facts := &EvaluatorsFacts{Shows: tree.Top, LastTick: theLastTick}
	for n, e := range g.evaluated {
		if !tree.Has[e.puts.Name()] {
			continue
		}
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
				if tree.Has[out.Name()] {
					to = append(to, evaluating.Trigger{Output: out})
				}
			}
			if len(to) > 0 {
				facts.Reporters = append(facts.Reporters, listenerFacts(r.Name(), to))
			}
		}
	}
	_, changes := passing.Last(tree, g.theApp().lastChanges.Load().All())
	for _, c := range slices.Backward(changes) {
		facts.Changes = append(facts.Changes, changeFacts(c))
	}
	return facts
}

func changeFacts(c *passing.Change) ChangeFacts {
	is := ChangeFacts{Began: c.Began, Quiet: c.Quiet, State: c.Of, Told: c.Told}
	for _, r := range c.Ran {
		is.Ran = append(is.Ran, RanFacts{Evaluator: r.Evaluator, After: r.At.Sub(c.Began), New: r.Moved, Health: r.Health})
	}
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

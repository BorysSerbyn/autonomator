package engine

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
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
	facts := &EvaluatorsFacts{}
	for n, e := range g.evaluated {
		w := e.puts.Wired()
		facts.Each = append(facts.Each, EvaluatorFacts{listenerFacts(e.puts.Name(), w.Hears), n.Key(), w.Step, e.health()})
	}
	slices.SortFunc(facts.Each, func(a, b EvaluatorFacts) int {
		return cmp.Or(cmp.Compare(a.Step, b.Step), cmp.Compare(a.Name, b.Name))
	})
	for _, r := range g.theApp().reporters {
		var to []evaluating.Trigger
		for _, out := range r.listensTo() {
			to = append(to, evaluating.Trigger{Output: out})
		}
		facts.Reporters = append(facts.Reporters, listenerFacts(r.Name(), to))
	}
	for _, c := range slices.Backward(g.theApp().lastChanges.Load().each()) {
		facts.Changes = append(facts.Changes, c.facts())
	}
	return facts
}

func (g *graph) partOf(is watched, v StatusQuery) (*encodedStatus, error) {
	part, err := is.partFor(v)
	if err == nil && v.Detail == runstatus.DetailEvaluators {
		g.writer.betweenChanges(func() { part.Evaluators = g.evaluatorsFacts() })
	}
	return part, err
}

func (g *graph) follows(ctx context.Context, v StatusQuery, send func(*encodedStatus) error) error {
	if v.Detail == runstatus.DetailEvaluators {
		return g.followsEvaluators(ctx, v, send)
	}
	return g.watching.follow(ctx, v, send)
}

const evaluatorsShownEvery = 200 * time.Millisecond

func (g *graph) followsEvaluators(ctx context.Context, v StatusQuery, send func(*encodedStatus) error) error {
	for {
		changed := g.writer.changesTo(partOf(theAppsKey, theLastChanges))
		var shown watched
		var known bool
		var evaluators *EvaluatorsFacts
		g.writer.betweenChanges(func() {
			if shown, _, known = g.theApp().watched.Last(); known {
				evaluators = g.evaluatorsFacts()
			}
		})
		if known {
			part, err := shown.partFor(v)
			if err != nil {
				return err
			}
			part.Evaluators = evaluators
			if err := send(part); err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-changed:
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(evaluatorsShownEvery):
		}
	}
}

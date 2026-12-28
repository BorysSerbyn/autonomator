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

func (g *graph) evaluatorsFacts(waves []WaveFacts) *EvaluatorsFacts {
	facts := &EvaluatorsFacts{Waves: waves}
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
	return facts
}

func (g *graph) partOf(is watched, v StatusQuery) (*encodedStatus, error) {
	part, err := is.partFor(v)
	if err == nil && v.Detail == runstatus.DetailEvaluators {
		var waves []WaveFacts
		g.writer.betweenChanges(func() { waves = g.waves.facts(g.theApp().watched.Name()) })
		part.Evaluators = g.evaluatorsFacts(waves)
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

type watchedOnce struct {
	shown watched
	known bool
	waves []WaveFacts
	next  <-chan struct{}
}

func (g *graph) followsEvaluators(ctx context.Context, v StatusQuery, send func(*encodedStatus) error) error {
	watched := g.theApp().watched
	for {
		var is watchedOnce
		g.writer.betweenChanges(func() {
			is.shown, _, is.known = watched.Last()
			is.waves, is.next = g.waves.facts(watched.Name()), g.waves.onceMore()
		})
		if is.known {
			part, err := is.shown.partFor(v)
			if err != nil {
				return err
			}
			part.Evaluators = g.evaluatorsFacts(is.waves)
			if err := send(part); err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-is.next:
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(evaluatorsShownEvery):
		}
	}
}

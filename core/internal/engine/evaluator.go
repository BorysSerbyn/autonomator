package engine

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/passing"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type whatMoved struct {
	moved any
	soFar []passing.Change
}

func changesSoFar(ev occurrence.Observed) []passing.Change {
	if is, has := ev.Says.(*whatMoved); has {
		return is.soFar
	}
	return nil
}

const workOut = "work out "

func (g *graph) evaluator[V any](of thing, name string, works evaluating.Function[V]) *evaluating.Output[V] {
	out := evaluating.NewOutput(partOf(of.Key(), name), works)
	f := &Evaluator{g: g, node: of, does: deed{name: workOut + out.Name()}, kind: sequencer.Evaluator, triggers: inputsOf(works)}
	f.act = func(ctx context.Context, _ *App, by sequencer.Fired) (is toWhoListens, err error) {
		to, moved, err := out.WorksOut()
		if err != nil {
			logf("%s can't be worked out: %v", out.Name(), err)
		}
		ran := passing.Ran{Evaluator: out.Name(), At: to.At, Moved: moved, Was: healthOf(to.Was), Health: healthOf(to.Is)}
		for _, c := range by.Because {
			c.Through(ran)
		}
		if !moved {
			return is, err
		}
		if g.lists.Changed(slices.Values([]string{out.Name()})) {
			g.sequencer.Takes(ctx, signalOf(partOf(theAppsKey, whoseListsMoved)))
		}
		told := &whatMoved{moved: to}
		if ran.TurnedRed() || len(g.toldOf(out.Name())) > 0 {
			told.soFar = passing.SoFar(by.Because)
		}
		if ran.TurnedRed() {
			out.Keeps(told.soFar)
		}
		return toWhoListens{&sequencer.Event{Stream: f.Name(), At: to.At, Says: told}}, err
	}
	of.tendedBy().evaluates(evaluates{f, out, &outputStream{g, of, out.Name()}, func() runstatus.Health {
		last, _, _ := out.Last()
		return healthOf(last)
	}})
	return out
}

func (g *graph) toldOf(output string) []sequencer.Hook {
	return slices.DeleteFunc(g.sequencer.WhoHears(output), func(h sequencer.Hook) bool { return h.Kind() == sequencer.Evaluator })
}

type outputStream struct {
	g    *graph
	node statustree.Node
	name string
}

func (s *outputStream) Name() string { return s.name }

func (g *graph) whatEachHears(output string) (names []string) {
	for _, t := range g.sequencer.WhatAPipeHears(workOut + output) {
		names = append(names, cmp.Or(t.What, t.From))
	}
	return names
}

func (s *outputStream) of() statustree.Node { return s.node }

func (*outputStream) whyFailed() string { return "" }

func (s *outputStream) itsList() (hears []sequencer.Topic, restsOn []string) {
	return []sequencer.Topic{{From: workOut + s.name}}, nil
}

func (*outputStream) Kind() sequencer.Kind { return sequencer.Stream }

func (*outputStream) AtMost() time.Duration { return 0 }

func (*outputStream) Wants(ev sequencer.Event, _ bool) (sequencer.Event, bool) { return ev, true }

func (s *outputStream) Fire(ctx context.Context, by sequencer.Fired) error {
	for _, ev := range by.Observed {
		ev.Stream = s.name
		s.g.sequencer.Takes(ctx, ev)
	}
	return nil
}

func healthOf[V any](is V) runstatus.Health {
	if of, has := any(is).(interface{ Health() runstatus.Health }); has {
		return of.Health()
	}
	return ""
}

func outputNow[V any](g *graph, out *evaluating.Output[V]) (is V, err error) {
	defer func() {
		if failed := recover(); failed != nil {
			err = fmt.Errorf("%s can't be worked out: %v", out.Name(), failed)
		}
	}()
	g.writer.betweenChanges(func() { is = evaluating.Now(out) })
	return is, nil
}

type inputs struct {
	of interface {
		Triggers() []evaluating.Trigger
		RestsOn() []evaluating.Trigger
	}
}

func inputsOf[V any](works evaluating.Function[V]) evaluating.Input[[]fromInput] {
	return inputs{works}
}

func (in inputs) Triggers() []evaluating.Trigger { return in.of.RestsOn() }

func (inputs) RestsOn() []evaluating.Trigger { return nil }

func (in inputs) Given(*evaluating.Look) (once []fromInput, known bool) {
	seen := map[evaluating.Trigger]bool{}
	for _, t := range in.of.Triggers() {
		if !seen[t] {
			seen[t] = true
			once = append(once, fromInput{Trigger: t})
		}
	}
	return once, true
}

func outputIn[V any](ev occurrence.Observed) (is evaluating.Moved[V], there bool) {
	if told, has := ev.Says.(*whatMoved); has {
		is, there = told.moved.(evaluating.Moved[V])
	}
	return is, there && !is.Gone
}

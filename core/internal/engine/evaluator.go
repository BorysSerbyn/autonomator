package engine

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/passing"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type whatMoved struct {
	moved any
	soFar []passing.Change
}

func changesSoFar(ev sequencer.Event) []passing.Change {
	if is, has := ev.Says.(*whatMoved); has {
		return is.soFar
	}
	return nil
}

func (g *graph) evaluator[V any](of thing, name string, works evaluating.Function[V]) *evaluating.Output[V] {
	out := evaluating.NewOutput(state.PartOf(of.Key(), name), works)
	f := &Evaluator{g: g, node: of, does: deed{name: "work out " + out.Name()}, feeds: out.Name(), kind: sequencer.Evaluator, triggers: inputsOf(works)}
	f.act = func(ctx context.Context, _ *App, by sequencer.Fired) (told toWhoListens, err error) {
		to, moved, err := out.WorksOut()
		if err != nil {
			logf("%s can't be worked out: %v", out.Name(), err)
		}
		was, is := healthOf(to.Was), healthOf(to.Is)
		ran := passing.Ran{Evaluator: out.Name(), At: to.At, Moved: moved, TurnedRed: moved && was != runstatus.HealthError && is == runstatus.HealthError, Health: string(is)}
		for _, c := range by.Because {
			c.Through(ran)
		}
		if !moved {
			return told, err
		}
		g.state.PassesOn(ctx, out.Name())
		says := &whatMoved{moved: to}
		if ran.TurnedRed || len(g.toldOf(out.Name())) > 0 {
			says.soFar = passing.SoFar(by.Because)
		}
		if ran.TurnedRed {
			out.Keeps(says.soFar)
		}
		return toWhoListens{&sequencer.Event{Stream: out.Name(), Says: says}}, err
	}
	of.tendedBy().evaluates(evaluates{f, out, func() runstatus.Health {
		last, _, _ := out.Last()
		return healthOf(last)
	}})
	return out
}

func (g *graph) toldOf(output string) []sequencer.Hook {
	return slices.DeleteFunc(g.sequencer.WhoHears(output), func(h sequencer.Hook) bool { return h.Kind() == sequencer.Evaluator })
}

func (g *graph) whatEachHears(output string) (names []string) {
	for _, t := range g.sequencer.WhatGoesInto(output) {
		names = append(names, cmp.Or(t.What, t.From))
	}
	return names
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
	g.state.Between(func() { is = evaluating.Now(out) })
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

func outputIn[V any](ev sequencer.Event) (is evaluating.Moved[V], there bool) {
	if told, has := ev.Says.(*whatMoved); has {
		is, there = told.moved.(evaluating.Moved[V])
	}
	return is, there && !is.Gone
}

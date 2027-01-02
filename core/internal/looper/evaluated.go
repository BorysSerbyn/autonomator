package looper

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/passing"
)

type Evaluated struct {
	hook *Hook
	Of   Thing
	Puts evaluating.Heard
	Last func() (is any)
}

func (e Evaluated) Step() int { return e.hook.of.loop.sequencer.Step(e.hook.fires()) }

func (e Evaluated) Hears() (pieces, outputs []string) {
	for _, t := range e.hook.of.loop.sequencer.WhatGoesInto(e.Puts.Name()) {
		if t.From == StateChanges {
			pieces = append(pieces, t.What)
		} else {
			outputs = append(outputs, t.From)
		}
	}
	return pieces, outputs
}

func (e Evaluated) Tells() []*Hook { return e.hook.of.loop.toldOf(e.Puts.Name()) }

func (l *Loop) Evaluated(yield func(Evaluated) bool) {
	for _, n := range l.All() {
		for _, e := range n.node().evaluators {
			if !yield(e) {
				return
			}
		}
	}
}

type news struct {
	moved any
	soFar []passing.Change
}

func outputIn[V any](ev Event) (is evaluating.Moved[V], there bool) {
	if told, has := ev.Says.(*news); has {
		is, there = told.moved.(evaluating.Moved[V])
	}
	return is, there && !is.Gone
}

func evaluator[V any](n *Node, output *evaluating.Output[V], works evaluating.Function[V]) Evaluated {
	l := n.loop
	h := &Hook{of: n, kind: sequencer.Evaluator, deed: Deed{name: "work out " + output.Name()}.Within(0), triggers: inputs{works}, feeds: output.Name()}
	h.act = func(ctx context.Context, by Fired) (is puts, err error) {
		to, moved, err := output.WorksOut()
		if err != nil {
			l.Log("%s can't be worked out: %v", output.Name(), err)
		}
		ran := passing.Ran{Evaluator: output.Name(), At: to.At, Moved: moved, Was: l.InAWord(to.Was), Is: l.InAWord(to.Is)}
		for _, c := range by.Because {
			c.Through(ran)
		}
		if !moved {
			return is, err
		}
		l.state.PassesOn(ctx, output.Name())
		says, turned := &news{moved: to}, !to.Gone && ran.Was != ran.Is
		if turned || len(l.toldOf(output.Name())) > 0 {
			says.soFar = passing.SoFar(by.Because)
		}
		if turned {
			output.Keeps(says.soFar)
		}
		return puts{out: func(ctx context.Context) error {
			l.sequencer.Takes(ctx, Event{Stream: output.Name(), Says: says})
			return nil
		}}, err
	}
	return Evaluated{h, n.thing, output, func() any {
		last, _, _ := output.Last()
		return last
	}}
}

func (l *Loop) toldOf(output string) (hooks []*Hook) {
	for _, h := range l.sequencer.WhoHears(output) {
		if h.Kind() != sequencer.Evaluator {
			hooks = append(hooks, hookOf(h))
		}
	}
	return hooks
}

func (l *Loop) WhatGoesInto(output string) (names []string) {
	for _, t := range l.sequencer.WhatGoesInto(output) {
		names = append(names, cmp.Or(t.What, t.From))
	}
	return names
}

func (l *Loop) Now[V any](output *evaluating.Output[V]) (is V, err error) {
	defer func() {
		if failed := recover(); failed != nil {
			err = fmt.Errorf("%s can't be worked out: %v", output.Name(), failed)
		}
	}()
	l.state.Between(func() { is = evaluating.Now(output) })
	return is, nil
}

type inputs struct {
	of interface {
		Triggers() []evaluating.Trigger
		RestsOn() []evaluating.Trigger
	}
}

func (in inputs) Triggers() []evaluating.Trigger { return in.of.RestsOn() }

func (inputs) RestsOn() []evaluating.Trigger { return nil }

func (in inputs) Given(*evaluating.Look) (once []trigger, known bool) {
	var seen []evaluating.Trigger
	for _, t := range in.of.Triggers() {
		if !slices.Contains(seen, t) {
			seen = append(seen, t)
			once = append(once, fromInput(t))
		}
	}
	return once, true
}

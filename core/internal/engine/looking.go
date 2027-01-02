package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
)

func (f *flow[In, Out]) alsoHears(each ...In) *flow[In, Out] {
	f.triggers = evaluating.Fixed(append(evaluating.Now(f.triggers), each...))
	return f
}

func (g *graph) looksEvery[T thing](of T, d deed, read changing[T], beat fromOutside, more ...fromOutside) *Sensor {
	on, canLook := append([]fromOutside{beat}, more...), g.canLook(of, d)
	for i, t := range on {
		if t.Stream == itsTime && t.from == nil {
			on[i] = t.notBefore(canLook)
		}
	}
	if d.local {
		on = append(on, whatsLeftToSetUp.about(theAppsKey).onlyWhile(beat.while))
	}
	s := g.sensor(of, d, read, append(on, aCheck.about(theAppsKey).onlyWhile(beat.while))...)
	return s.alsoHears(whatIsOutdated.about(of.Key()).onlyWhile(beat.while).heardOnlyIf(s.isOutdated))
}

func (g *graph) check[T thing](of T, d deed, read changing[T], beat fromOutside, more ...fromOutside) *Sensor {
	s := g.looksEvery(of, d, read, beat, append(more, aCheck.about(of.Key()))...).outdatedWhile(func() bool { return !isChecked(of) })
	of.tendedBy().checker = s
	return s
}

func (g *graph) looks() evaluating.Input[bool] { return evaluating.Of1(&g.theApp().looks, isKept) }

func (g *graph) canLook(of thing, d deed) evaluating.Input[bool] {
	var can evaluating.Input[bool] = evaluating.Of1(&g.theApp().runner, isKept)
	if d.local {
		can = g.looks()
	}
	if by, is := of.(definedByFile); is {
		return evaluating.Of2(can, &by.fromFile().taken, func(can bool, taken *fileTaken) bool { return can && taken != nil })
	}
	return can
}

func (g *graph) onceLooked(ctx context.Context, which func(*Sensor) bool) error {
	var hooks []*Sensor
	for n := range all[thing](g) {
		for _, h := range n.tendedBy().sensors {
			if s := h.(*Sensor); which(s) {
				hooks = append(hooks, s)
			}
		}
	}
	return g.sequencer.OnceDone(ctx, hooks...)
}

func readsAfresh(by sequencer.Fired) bool {
	return slices.ContainsFunc(by.Observed, func(ev sequencer.Event) bool { return ev.Stream != itsTime })
}

func mayKeepItsReading(h Hook, by sequencer.Fired) bool {
	return !readsAfresh(by) && h.whyFailed() == ""
}

func (f *flow[In, Out]) outdatedWhile(so func() bool) *flow[In, Out] {
	f.outdated = so
	return f
}

func (g *graph) readsWhatsOutdated(ctx context.Context) error {
	enough, done := aMinuteAtMost(ctx)
	defer done()
	for {
		began, outdated := time.Now(), g.whatsOutdated()
		if err := g.follows(enough, whatIsOutdated.to(outdated...)); err != nil || !actedSince(began, outdated) {
			return err
		}
	}
}

func (g *graph) whatsOutdated() (outdated []thing) {
	for n := range all[thing](g) {
		if slices.ContainsFunc(n.tendedBy().sensors, func(h Hook) bool { return h.(*Sensor).isOutdated() }) {
			outdated = append(outdated, n)
		}
	}
	return outdated
}

func (g *graph) onceDone(ctx context.Context, hooks ...Hook) error {
	return errors.Join(g.sequencer.OnceDone(ctx, hooks...), g.sequencer.OnceBuilt(ctx))
}

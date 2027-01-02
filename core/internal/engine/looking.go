package engine

import (
	"context"
	"errors"
	"iter"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
)

type reach bool

const (
	here     reach = true
	wherever reach = false
)

func (g *graph) looksEvery[T thing](of T, at reach, d looper.Deed, read looper.Reading[T], beat looper.FromOutside, more ...looper.FromOutside) *look {
	l, on, canLook := &look{local: bool(at)}, append([]looper.FromOutside{beat}, more...), g.canLook(of, at)
	for i, t := range on {
		if t.Waker().Stream == string(looper.ItsTime) && !t.SaysFromWhen() {
			on[i] = t.NotBefore(canLook)
		}
	}
	asked := []looper.FromOutside{aCheck.about(g.theApp()), whatIsOutdated.about(of).OnlyIf(l.isOutdated)}
	if l.local {
		asked = append(asked, whatsLeftToSetUp.about(g.theApp()))
	}
	for _, t := range asked {
		on = append(on, t.OnlyWhile(beat.While()))
	}
	l.Hook = looper.Sensor(of, d, read, on...)
	of.tendedBy().looks = append(of.tendedBy().looks, l)
	return l
}

func (g *graph) checks[T thing](of T, at reach, d looper.Deed, read looper.Reading[T], beat looper.FromOutside, more ...looper.FromOutside) *look {
	l := g.looksEvery(of, at, d, read, beat, append(more, aCheck.about(of))...)
	l.outdatedWhile(func() bool { return !isChecked(of) })
	of.tendedBy().checker = l.Hook
	return l
}

func (g *graph) canLook(of thing, at reach) evaluating.Input[bool] {
	can := g.theApp().RunsStreams()
	if at == here {
		can = g.theApp().MayLook()
	}
	if by, is := of.(definedByFile); is {
		return evaluating.Of2(can, &by.fromFile().taken, func(can bool, taken *fileTaken) bool { return can && taken != nil })
	}
	return can
}

func (g *graph) onceEachSensorLooked(ctx context.Context) error {
	return g.OnceDone(ctx, slices.Collect(g.hooksThat(func(h *looper.Hook) bool { return h.Kind() == looper.ASensor }))...)
}

func (g *graph) onceWhatsHereIsLookedAt(ctx context.Context) error {
	var hooks []*looper.Hook
	for n := range all[thing](g) {
		for _, l := range n.tendedBy().looks {
			if l.local {
				hooks = append(hooks, l.Hook)
			}
		}
	}
	return g.OnceDone(ctx, hooks...)
}

func (g *graph) hooksThat(are func(*looper.Hook) bool) iter.Seq[*looper.Hook] {
	return func(yield func(*looper.Hook) bool) {
		for h := range g.Hooks() {
			if are(h) && !yield(h) {
				return
			}
		}
	}
}

func readsAfresh(by looper.Fired) bool {
	return slices.ContainsFunc(by.Events, func(ev looper.Event) bool { return ev.Stream != string(looper.ItsTime) })
}

func mayKeepItsReading(h *looper.Hook, by looper.Fired) bool {
	return !readsAfresh(by) && h.Failed() == ""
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
		if slices.ContainsFunc(n.tendedBy().looks, (*look).isOutdated) {
			outdated = append(outdated, n)
		}
	}
	return outdated
}

func (g *graph) onceDone(ctx context.Context, hooks ...*looper.Hook) error {
	return errors.Join(g.OnceDone(ctx, hooks...), g.OnceBuilt(ctx))
}

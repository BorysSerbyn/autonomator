package looper

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/sequencer"
)

type (
	Fired = sequencer.Fired
	Turn  = sequencer.Turn
)

var ErrStuck = sequencer.ErrStuck

type Kind string

const (
	ASensor     Kind = "sensor"
	AnAutomator Kind = "automator"
	AController Kind = "controller"
	AnEvaluator Kind = "evaluator"
	AnActuator  Kind = "actuator"
	AReporter   Kind = "reporter"
)

var kindOf = map[sequencer.Kind]Kind{sequencer.Sensor: ASensor, sequencer.Automator: AnAutomator, sequencer.Evaluator: AnEvaluator, sequencer.Actuator: AnActuator, sequencer.Reporter: AReporter,
	sequencer.Builder: AController, sequencer.Controller: AController, sequencer.Unawaited: AController}

type Hook struct {
	of       *Node
	kind     sequencer.Kind
	deed     Deed
	triggers evaluating.Input[[]trigger]
	act      action
	feeds    string
	last     atomic.Pointer[lastRun]
}

type action func(ctx context.Context, by Fired) (puts, error)

type puts struct {
	out   func(ctx context.Context) error
	asked string
}

type lastRun struct {
	ended time.Time
	asked string
}

func (h *Hook) Name() string { return h.deed.name }

func (h *Hook) Short() string { return h.deed.short }

func (h *Hook) Kind() Kind { return kindOf[h.kind] }

func (h *Hook) Of() Thing { return h.of.thing }

func (h *Hook) Failed() (why string) { return h.of.failed.Load().why(h) }

func (h *Hook) LastRan() time.Time { return h.lastRan().ended }

func (h *Hook) lastRan() lastRun {
	if last := h.last.Load(); last != nil {
		return *last
	}
	return lastRun{}
}

func (h *Hook) WokenBy() (each []Waker) {
	for _, t := range evaluating.Now(h.triggers) {
		if evaluating.Now(t.inForce()) {
			each = append(each, t.waker)
		}
	}
	return each
}

type firing Hook

func (h *Hook) fires() *firing { return (*firing)(h) }

func hookOf(h sequencer.Hook) *Hook { return (*Hook)(h.(*firing)) }

func (f *firing) Name() string { return f.deed.name }

func (f *firing) Kind() sequencer.Kind { return f.kind }

func (f *firing) AtMost() time.Duration { return f.deed.atMost() }

func (f *firing) IsAwaited() bool { return !f.deed.isntWaited }

func (f *firing) Feeds() (pipe string) { return f.feeds }

func (f *firing) Wants(ev Event) (as Event, wanted bool) {
	if ev.JustSubscribed() || f.kind == sequencer.Evaluator {
		return ev, true
	}
	for _, t := range evaluating.Now(f.triggers) {
		if as, wanted = t.hears(f.deed.name, ev); wanted {
			return as, true
		}
	}
	return ev, false
}

func (f *firing) Fire(ctx context.Context, by Fired) error {
	h, pace := (*Hook)(f), f.deed.pace
	last := h.lastRan()
	if left := pace.left(last.ended); left > 0 && !f.of.isNeededSince(last.ended) {
		by.Again(left)
		return nil
	}
	puts, err := f.act(ctx, by)
	if puts.asked != "" && puts.asked == last.asked {
		return nil
	}
	if puts.out != nil {
		err = errors.Join(err, puts.out(ctx))
	}
	if err != nil && pace.RetryAfter > 0 {
		by.Again(pace.RetryAfter)
	}
	if f.kind != sequencer.Evaluator && f.kind != sequencer.Automator && (puts.out != nil || err != nil || h.Failed() != "") {
		f.of.ran(h, puts.asked, err)
	}
	return err
}

func (h *Hook) hears() (to []sequencer.Topic, restsOn []string) {
	rests := h.triggers.Triggers()
	for _, t := range evaluating.Now(h.triggers) {
		in := t.inForce()
		if evaluating.Now(in) {
			to = append(to, t.topic)
		}
		rests = append(rests, in.Triggers()...)
	}
	for _, t := range rests {
		restsOn = append(restsOn, t.Name())
	}
	return to, restsOn
}

type Job struct {
	does  func(ctx context.Context) error
	asked string
}

func Do(does func(ctx context.Context) error) Job { return Job{does: does} }

func (j Job) OnceFor(request string) Job {
	j.asked = request
	return j
}

func (j Job) IsNone() bool { return j.does == nil }

func (j Job) putOut() puts { return puts{j.does, j.asked} }

func writes[T Thing](of T, change Change[T]) puts {
	if change == nil {
		return puts{}
	}
	n := of.node()
	return puts{out: func(ctx context.Context) error {
		return n.loop.Write(ctx, func(w Write) error {
			return n.itsOwn(w, func() error { return change(w, of) })
		})
	}}
}

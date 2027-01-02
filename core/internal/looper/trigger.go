package looper

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/state"
)

type (
	FromOutside          struct{ trigger }
	FromState            struct{ trigger }
	FromEvaluator[V any] struct{ trigger }

	FromInside interface{ inside() trigger }
)

func (t FromState) inside() trigger        { return t.trigger }
func (t FromEvaluator[V]) inside() trigger { return t.trigger }

type trigger struct {
	topic     sequencer.Topic
	waker     Waker
	wants     func(hook string, ev Event) bool
	allAsOne  bool
	isntShown bool
	while     evaluating.Input[bool]
	from      evaluating.Input[bool]
}

type Waker struct {
	Stream, Which string
	Thing         string
	Covers        []string
}

const (
	StateChanges = "state changes"

	ItsTime Stream[time.Duration] = "it's time"
)

func Every(d time.Duration) FromOutside {
	t := ItsTime.Only(d.String(), func(_ string, of time.Duration) bool { return of == d })
	t.allAsOne = true
	return t
}

func (s Stream[E]) Any() FromOutside {
	return FromOutside{trigger{topic: sequencer.Topic{From: string(s)}, waker: Waker{Stream: string(s)}}}
}

func (s Stream[E]) Only(which string, wants func(hook string, e E) bool) FromOutside {
	t := s.Any()
	t.waker.Which = which
	t.wants = func(hook string, ev Event) bool {
		e, is := ev.Says.(E)
		return is && (wants == nil || wants(hook, e))
	}
	return t
}

func (t FromOutside) About(of Keyed) FromOutside {
	t.topic.What, t.isntShown = of.Key(), true
	return t
}

func (t FromOutside) OnlyIf(so func() bool) FromOutside {
	wants := t.wants
	t.wants = func(hook string, ev Event) bool { return so() && (wants == nil || wants(hook, ev)) }
	return t
}

func (t FromOutside) OnlyWhile(so evaluating.Input[bool]) FromOutside {
	t.while = so
	return t
}

func (t FromOutside) NotBefore(so evaluating.Input[bool]) FromOutside {
	t.from = so
	return t
}

func (t FromOutside) SaysFromWhen() bool { return t.from != nil }

func (t FromOutside) Waker() Waker { return t.waker }

func ChangeTo(of Keyed) FromState { return ChangeOf(of.Key()).ShownAsOf(of) }

func ChangeToIts(of Keyed, value string) FromState {
	return ChangeOf(PartOf(of.Key(), value)).ShownAsOf(of)
}

func ChangeToWhatIts(of Keyed, holds interface{ Triggers() []evaluating.Trigger }) FromState {
	return ChangeOf(holds.Triggers()[0].Piece).ShownAsOf(of)
}

func ChangeOf(piece string) FromState {
	return FromState{trigger{topic: sequencer.Topic{From: StateChanges, What: piece}}}
}

func PartOf(thing, value string) string { return state.PartOf(thing, value) }

func (t FromState) ShownAsOf(of Keyed) FromState {
	t.waker.Thing = of.Key()
	return t
}

func (t FromState) OnlyWhile(so evaluating.Input[bool]) FromState {
	t.while = so
	return t
}

func Covers(by Thing, wider FromState, each ...FromState) FromState {
	wider.waker.Covers = make([]string, len(each))
	for i, narrower := range each {
		wider.waker.Covers[i] = narrower.topic.What
	}
	l := by.node().loop
	l.state.Listens(by, func() { l.state.Moved(wider.topic.What) }, wider.waker.Covers...)
	return wider
}

func OutputOf[V any](of *evaluating.Output[V]) FromEvaluator[V] {
	return FromEvaluator[V]{fromOutput(of)}
}

func fromOutput(of evaluating.Heard) trigger {
	return trigger{topic: sequencer.Topic{From: of.Name()}, waker: Waker{Stream: of.Name()}}
}

func (t FromEvaluator[V]) OnlyWhile(so evaluating.Input[bool]) FromEvaluator[V] {
	t.while = so
	return t
}

func fromInput(of evaluating.Trigger) trigger {
	if of.Output != nil {
		return fromOutput(of.Output)
	}
	return trigger{topic: sequencer.Topic{From: StateChanges, What: of.Piece}, waker: Waker{Stream: of.Piece}}
}

func (t trigger) While() evaluating.Input[bool] {
	if t.while == nil {
		return evaluating.Fixed(true)
	}
	return t.while
}

func (t trigger) inForce() evaluating.Input[bool] {
	if t.from == nil {
		return t.While()
	}
	return evaluating.Of2(t.While(), t.from, func(while, from bool) bool { return while && from })
}

func (t trigger) hears(hook string, ev Event) (as Event, wanted bool) {
	if t.topic.From != ev.Stream || t.topic.What != "" && t.topic.What != ev.About || t.wants != nil && !t.wants(hook, ev) {
		return ev, false
	}
	if t.allAsOne {
		return Event{Stream: ev.Stream}, true
	}
	return ev, true
}

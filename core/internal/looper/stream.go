package looper

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/outside"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/sequencer"
)

type (
	Event  = sequencer.Event
	Source = outside.Source
	Runner = outside.Runner
	Run    = outside.Run
	Went   = outside.Went

	Stream[E any]   string
	Bringing[E any] func(ctx context.Context, tell func(E)) error
)

const MaxBackoff = outside.MaxBackoff

func NeverStarted(why error) error { return outside.NeverStarted(why) }

func (s Stream[E]) From(brings Bringing[E]) Source {
	return func(ctx context.Context, tell func(Event)) error {
		return brings(ctx, func(e E) { tell(s.saying(e)) })
	}
}

func (s Stream[E]) saying(e E) Event { return Event{Stream: string(s), Says: e} }

func (s Stream[E]) Saying(each ...E) []Event {
	evs := make([]Event, len(each))
	for i, e := range each {
		evs[i] = s.saying(e)
	}
	return evs
}

func (s Stream[E]) SayingOf(what Keyed, e E) Event {
	ev := s.saying(e)
	ev.About = what.Key()
	return ev
}

func (s Stream[E]) In(by Fired) (each []E) {
	for _, ev := range by.Events {
		if e, is := ev.Says.(E); is && ev.Stream == string(s) {
			each = append(each, e)
		}
	}
	return each
}

package outside

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/sequencer"
)

type Stream[E any] string

type Bringing[E any] func(ctx context.Context, tell func(E)) error

func (s Stream[E]) From(brings Bringing[E]) Source {
	return func(ctx context.Context, tell func(sequencer.Event)) error {
		return brings(ctx, func(e E) { tell(s.saying(e)) })
	}
}

func (s Stream[E]) saying(e E) sequencer.Event { return sequencer.Event{Stream: string(s), Says: e} }

func (s Stream[E]) Saying(each ...E) []sequencer.Event {
	evs := make([]sequencer.Event, len(each))
	for i, e := range each {
		evs[i] = s.saying(e)
	}
	return evs
}

func (s Stream[E]) In(by sequencer.Fired) (each []E) {
	for _, ev := range by.Events {
		if e, is := ev.Says.(E); is && ev.Stream == string(s) {
			each = append(each, e)
		}
	}
	return each
}

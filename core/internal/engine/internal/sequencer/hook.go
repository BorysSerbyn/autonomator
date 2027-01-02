package sequencer

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/passing"
)

type Event struct {
	Stream, About string
	Says          any
}

type JustSubscribed struct{}

func (e *Event) JustSubscribed() bool { return e.Says == JustSubscribed{} }

type Hook interface {
	Name() string
	Kind() Kind
	AtMost() time.Duration
	IsAwaited() bool
	Feeds() (pipe string)
	Wants(ev Event) (as Event, wanted bool)
	Fire(ctx context.Context, by Fired) error
}

type Fired struct {
	Events  []Event
	Because []*passing.Change
	again   *time.Duration
}

func (f Fired) Again(after time.Duration) {
	if f.again != nil {
		*f.again = after
	}
}

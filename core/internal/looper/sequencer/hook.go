package sequencer

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/passing"
)

type Event struct {
	Stream, About, ID string
	Says              any
}

func (e *Event) isTheSame(as *Event) bool {
	if e.ID != "" {
		return e.ID == as.ID && e.Stream == as.Stream && e.About == as.About
	}
	return *e == *as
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

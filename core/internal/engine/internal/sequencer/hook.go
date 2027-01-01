package sequencer

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/passing"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type Event = occurrence.Observed

type Hook interface {
	Name() string
	Kind() Kind
	AtMost() time.Duration
	IsAwaited() bool
	Feeds() (pipe string)
	Wants(ev Event, again bool) (as Event, wanted bool)
	Fire(ctx context.Context, by Fired) error
}

type Fired struct {
	Observed []Event
	Because  []*passing.Change
	again    *time.Duration
}

func (f Fired) Again(after time.Duration) {
	if f.again != nil {
		*f.again = after
	}
}

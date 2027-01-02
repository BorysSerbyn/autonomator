package sequencer

import (
	"context"
	"reflect"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/passing"
)

type Event struct {
	Stream, About, ID string
	Says              any
}

func (e *Event) isTheSame(as *Event) bool {
	if e.ID != "" {
		return e.ID == as.ID && e.isAlike(as)
	}
	return as.ID == "" && e.isAlike(as) && (e.Says == nil || reflect.ValueOf(e.Says).Comparable()) && e.Says == as.Says
}

func (e *Event) isAlike(as *Event) bool { return e.Stream == as.Stream && e.About == as.About }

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
	Events []Event
	Turn
}

type Turn struct {
	Because []*passing.Change
	again   *time.Duration
}

func (t Turn) Again(after time.Duration) {
	if t.again != nil {
		*t.again = after
	}
}

func (t Turn) Began() time.Time {
	at := time.Now()
	for _, c := range t.Because {
		if !c.Began.IsZero() && c.Began.Before(at) {
			at = c.Began
		}
	}
	return at
}

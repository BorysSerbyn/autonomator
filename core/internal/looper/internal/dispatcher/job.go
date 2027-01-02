package dispatcher

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/state"
)

var (
	ErrFull          = errors.New("too many of its jobs wait already")
	ErrGaveWay       = errors.New("a newer one goes in its place")
	ErrTooManyHeldUp = errors.New("too much came while it was held up")
)

type For[Why any] interface {
	Empty() bool
	Earliest() time.Time
	Without(others Why) Why
	And(later Why) Why
	Latest(most int) (latest, older Why)
}

type Work[Why any] interface {
	IsFor(why Why)
	NothingLeft() bool
	MayBegin() bool
	Does(ctx context.Context, starts Starts) Left
	HeldUp() Work[Why]
	Queued(w state.Write, since time.Time)
	Dropped(w state.Write, why error)
}

type Starts func(write func(w state.Write) error) error

type Left struct {
	StillWaits bool
	ToDo       func(ctx context.Context)
}

type Way struct {
	OneAtATime  bool
	OnlyLatest  bool
	InBatches   bool
	AfterOthers bool
	StaleAfter  time.Duration
}

type job[Why For[Why], Shown any] struct {
	of    string
	why   Why
	way   Way
	work  Work[Why]
	shown *Shown
	came  time.Time
	taken time.Time

	cantBegin bool
	stands    Standing
}

func (j *job[Why, Shown]) goesStaleAt() time.Time {
	at := j.came.Round(0)
	if happened := j.why.Earliest().Round(0); !happened.IsZero() && happened.Before(at) {
		at = happened
	}
	switch {
	case j.way.AfterOthers:
		return at.Add(2 * forever)
	case j.way.StaleAfter == 0:
		return j.came.Add(forever)
	}
	return at.Add(j.way.StaleAfter)
}

const forever = 100 * 365 * 24 * time.Hour

func order[Why For[Why], Shown any](a, b *job[Why, Shown]) int {
	return cmp.Or(a.goesStaleAt().Compare(b.goesStaleAt()), strings.Compare(a.of, b.of))
}

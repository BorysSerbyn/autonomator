package dispatch

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

var (
	ErrFull    = fmt.Errorf("not run: %d runs of it are waiting already", MaxPending)
	ErrGaveWay = errors.New("a newer run of it goes in its place")

	ErrTooManyHeldUp = fmt.Errorf("not run: %d events of it were waiting already", MaxHeldUp)
)

type Job struct {
	Why    occurrence.Actual
	Way    Way
	Work   Work
	line   *history.Entry
	atOnce func(ctx context.Context) error
	at     time.Time
	taken  time.Time

	cantBegin bool
}

type Work interface {
	NothingLeft() bool
	MayBegin() bool
	Does(ctx context.Context) Went
	IsFor(why occurrence.Actual)
	HeldUp() Work
	Queued(since time.Time)
	Dropped(w state.Write, why error)
}

type Went struct {
	StillWaits bool
	Left       func(ctx context.Context)
}

func AtOnce(does func(ctx context.Context) error) *Job { return &Job{atOnce: does} }

type Way struct {
	OneAtATime bool
	OnlyLatest bool
	InBatches  bool
	StaleAfter time.Duration
}

func (j *Job) of() string { return j.Why.Hook() }

func (j *Job) goesStaleAt() time.Time {
	at := j.at
	if happened := j.Why.Earliest(); !happened.IsZero() {
		at = occurrence.Earlier(happened, at)
	}
	switch {
	case j.Why.CatchesUp():
		return at.Add(2 * forever)
	case j.Way.StaleAfter == 0:
		return j.at.Add(forever)
	}
	return at.Add(j.Way.StaleAfter)
}

const forever = 100 * 365 * 24 * time.Hour

func order(a, b *Job) int {
	return cmp.Or(a.goesStaleAt().Compare(b.goesStaleAt()), strings.Compare(a.of(), b.of()))
}

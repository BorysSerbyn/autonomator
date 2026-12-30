package dispatch

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type Job struct {
	Why      occurrence.Actual
	Ask      any
	QueuedAt *time.Time
	Way      Way
	Admits   Admission
	Does     func(ctx context.Context, j Job)
	at       time.Time
}

type Way struct {
	OneAtATime bool
	OnlyLatest bool
	StaleAfter time.Duration
}

type Admission interface {
	Admits(ctx context.Context, j Job) (why occurrence.Actual, admitted bool)
	Full(j Job)
	Queued(j Job)
}

func (j Job) Of() string { return j.Why.Hook() }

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

func first(a, b *Job) bool {
	if sa, sb := a.goesStaleAt(), b.goesStaleAt(); !sa.Equal(sb) {
		return sa.Before(sb)
	}
	return a.Of() < b.Of()
}

package dispatch

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type Hook struct {
	name      string
	way       func(why occurrence.Actual) Way
	run       func(ctx context.Context, j Job) error
	admission Admission
}

func NewHook(name string, way func(why occurrence.Actual) Way, run func(ctx context.Context, j Job) error) *Hook {
	return &Hook{name, way, run, open{}}
}

func (h *Hook) AdmittedBy(a Admission) *Hook {
	h.admission = a
	return h
}

type Admission interface {
	Takes(j Job) bool
	Admits(ctx context.Context, j Job) (why occurrence.Actual, admitted bool)
	Late(j Job)
	Full(j Job)
	Outnumbered(j Job)
	Queued(j Job)
}

type open struct{}

func (open) Takes(Job) bool                                            { return true }
func (open) Admits(_ context.Context, j Job) (occurrence.Actual, bool) { return j.Why, true }
func (open) Late(Job)                                                  {}
func (open) Full(Job)                                                  {}
func (open) Outnumbered(Job)                                           {}
func (open) Queued(Job)                                                {}

func (h *Hook) Name() string { return h.name }

type Way struct {
	Turn       Turn
	Step       int
	OneAtATime bool
	Merges     bool
	Keeps      int
	OnlyIdle   bool
	Unawaited  bool
	StaleAfter time.Duration
}

func (w Way) awaited() bool { return w.Turn != Anytime && !w.Unawaited }

type Job struct {
	Why        occurrence.Actual
	Ask        any
	TakenOn    bool
	At         time.Time
	QueuedAt   *time.Time
	hook       *Hook
	way        Way
	awaited    []awaiting
	waitsUntil time.Time
	again      *time.Duration
}

func (j Job) Hook() string { return j.Why.Hook() }

func (j Job) Again(after time.Duration) {
	if j.again != nil {
		*j.again = after
	}
}

func (j *Job) keep(why occurrence.Actual) (outnumbered occurrence.Actual) {
	if j.way.Keeps > 0 {
		why, outnumbered = why.Newest(j.way.Keeps)
	}
	j.Why = why
	return outnumbered
}

func (j *Job) absorb(o *Job) (outnumbered occurrence.Actual) {
	outnumbered = j.keep(j.Why.With(o.Why))
	j.awaited = append(j.awaited, o.awaited...)
	j.waitsNoLongerThan(o.waitsUntil)
	return outnumbered
}

func (j *Job) ended(err error) {
	for _, w := range j.awaited {
		w.ended(err)
	}
	j.awaited = nil
}

func (j *Job) goesStaleAt() time.Time {
	at := j.At
	if happened := j.Why.Earliest(); !happened.IsZero() {
		at = occurrence.Earlier(happened, at)
	}
	switch {
	case j.Why.CatchesUp():
		return at.Add(2 * forever)
	case j.way.StaleAfter == 0:
		return j.At.Add(forever)
	}
	return at.Add(j.way.StaleAfter)
}

const forever = 100 * 365 * 24 * time.Hour

func first(a, b *Job) bool {
	if sa, sb := a.goesStaleAt(), b.goesStaleAt(); !sa.Equal(sb) {
		return sa.Before(sb)
	}
	return a.Hook() < b.Hook()
}

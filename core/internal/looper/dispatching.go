package looper

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/dispatcher"
)

const TheJobs = "jobs"

const JobsShowFor = dispatcher.Lately

var (
	ErrFull          = dispatcher.ErrFull
	ErrGaveWay       = dispatcher.ErrGaveWay
	ErrTooManyHeldUp = dispatcher.ErrTooManyHeldUp
)

const (
	IsStarting = dispatcher.Starting
	IsRunning  = dispatcher.Running
	IsQueued   = dispatcher.Queued
	IsPending  = dispatcher.Pending
	IsHeldUp   = dispatcher.HeldUp
	IsOver     = dispatcher.Over
)

type (
	Way      = dispatcher.Way
	MostJobs = dispatcher.Most
	Standing = dispatcher.Standing
	Starts   = dispatcher.Starts
	Left     = dispatcher.Left

	For[Why any]                       = dispatcher.For[Why]
	Work[Why any]                      = dispatcher.Work[Why]
	ListedJob[Why For[Why], Shown any] = dispatcher.Listed[Why, Shown]

	dispatches[Why For[Why], Shown any] = dispatcher.Dispatcher[Why, Shown]
)

type Dispatcher[Why For[Why], Shown any] struct{ *dispatches[Why, Shown] }

func NewDispatcher[Why For[Why], Shown any](l *Loop, most MostJobs) *Dispatcher[Why, Shown] {
	return &Dispatcher[Why, Shown]{dispatcher.New[Why, Shown](dispatcher.In{Going: l.Going, Under: l.sequencer.Under, Write: l.Write, Moved: l.jobsMoved}, most)}
}

func (l *Loop) jobsMoved(of ...string) {
	l.Moved(PartOf(l.app.Key(), TheJobs))
	for _, key := range of {
		l.Moved(PartOf(key, TheJobs))
	}
}

func (d *Dispatcher[Why, Shown]) Job(of string, why Why, way Way, work Work[Why]) Job {
	return Do(func(ctx context.Context) error { return dispatcher.Takes(ctx, d.dispatches, of, why, way, work) })
}

func (d *Dispatcher[Why, Shown]) GoesOn(of string) Job {
	if !dispatcher.HoldsUp(d.dispatches, of) {
		return Job{}
	}
	return Do(func(ctx context.Context) error { return dispatcher.GoesOn(ctx, d.dispatches, of) })
}

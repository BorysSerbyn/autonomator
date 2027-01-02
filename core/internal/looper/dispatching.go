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
	Job      = dispatcher.Job
	Way      = dispatcher.Way
	MostJobs = dispatcher.Most
	Standing = dispatcher.Standing
	Starts   = dispatcher.Starts
	Left     = dispatcher.Left

	For[Why any]                       = dispatcher.For[Why]
	Work[Why any]                      = dispatcher.Work[Why]
	ListedJob[Why For[Why], Shown any] = dispatcher.Listed[Why, Shown]
	Queue[Why For[Why], Shown any]     = dispatcher.Queue[Why, Shown]
)

func Do(does func(ctx context.Context) error) Job { return dispatcher.AtOnce(does) }

func NewQueue[Why For[Why], Shown any](l *Loop, most MostJobs) *Queue[Why, Shown] {
	return dispatcher.NewQueue[Why, Shown](l.dispatcher, most)
}

func (l *Loop) jobsMoved(of ...string) {
	l.Moved(PartOf(l.app.Key(), TheJobs))
	for _, key := range of {
		l.Moved(PartOf(key, TheJobs))
	}
}

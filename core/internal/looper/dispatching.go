package looper

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/dispatcher"
)

const (
	TheJobs    = "jobs"
	TheirTurns = "what starts and what's over"
)

const JobsShowFor = dispatcher.Lately

const (
	IsPending      = dispatcher.Pending
	IsInLine       = dispatcher.InLine
	IsHeld         = dispatcher.Held
	IsStarting     = dispatcher.Starting
	IsAboutToStart = dispatcher.AboutToStart
	IsRunning      = dispatcher.Running
	IsOver         = dispatcher.Over
)

var (
	ErrHeld  = dispatcher.ErrHeld
	ErrStops = dispatcher.ErrStops
)

type (
	Job      = dispatcher.Job
	Way      = dispatcher.Way
	Standing = dispatcher.Standing
	Work     = dispatcher.Work

	Queued[Is any]    = dispatcher.Queued[Is]
	ListedJob[Is any] = dispatcher.Listed[Is]
	Queue[Is any]     = dispatcher.Queue[Is]
)

func Do(does func(ctx context.Context) error) Job { return dispatcher.AtOnce(does) }

func NewQueue[Is any](l *Loop) *Queue[Is] {
	return dispatcher.NewQueue[Is](l.dispatcher)
}

func (l *Loop) jobsMoved(of string) { l.Moved(PartOf(l.app.Key(), TheJobs), PartOf(of, TheJobs)) }

func (l *Loop) oneIsOver(of string) { l.Moved(PartOf(of, TheirTurns)) }

func (l *Loop) turnsAreHeard(of string) error {
	ctx := context.Background()
	return l.Heard(ctx, Event{Stream: StateChanges, About: PartOf(of, TheirTurns)})(ctx)
}

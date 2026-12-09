package occurrence

import (
	"errors"
	"iter"
	"slices"
	"time"

	"github.com/robfig/cron/v3"
)

func Valid(expr string) error {
	_, err := cron.ParseStandard(expr)
	return err
}

var ErrNoFuture = errors.New("no future occurrences")

func Future(expr string, t time.Time) (iter.Seq[Occurrence], error) {
	if expr == "" {
		return nil, ErrNoFuture
	}
	sched, err := cron.ParseStandard(expr)
	if err != nil {
		return nil, err
	}
	return func(yield func(Occurrence) bool) {
		for t := sched.Next(t); !t.IsZero(); t = sched.Next(t) {
			if !yield(New(Schedule, t)) {
				return
			}
		}
	}, nil
}

func Next(expr string, t time.Time) (Occurrence, error) {
	future, err := Future(expr, t)
	if err != nil {
		return Occurrence{}, err
	}
	for o := range future {
		return o, nil
	}
	return Occurrence{}, ErrNoFuture
}

type Routine struct {
	Schedule   string      `json:"schedule"`
	Since      time.Time   `json:"since"`
	Off        []Span      `json:"off,omitempty"`
	Backfilled []time.Time `json:"backfilled,omitempty"`
}

type Span struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to,omitzero"`
}

func (r Routine) off(t time.Time) bool {
	return slices.ContainsFunc(r.Off, func(s Span) bool { return !t.Before(s.From) && (s.To.IsZero() || t.Before(s.To)) })
}

func (r Routine) Past(to time.Time) iter.Seq[Occurrence] {
	return func(yield func(Occurrence) bool) {
		backfilled := slices.Clone(r.Backfilled)
		slices.SortFunc(backfilled, func(a, b time.Time) int { return b.Compare(a) })
		backfilled = slices.CompactFunc(backfilled, time.Time.Equal)
		for t := range r.scheduled(to) {
			for ; len(backfilled) > 0 && !backfilled[0].Before(t); backfilled = backfilled[1:] {
				if !backfilled[0].After(to) && !backfilled[0].Equal(t) && !yield(New(Backfill, backfilled[0])) {
					return
				}
			}
			if !yield(New(Schedule, t)) {
				return
			}
		}
		for _, t := range backfilled {
			if !t.After(to) && !yield(New(Backfill, t)) {
				return
			}
		}
	}
}

func (r Routine) scheduled(to time.Time) iter.Seq[time.Time] {
	const most = 256
	return func(yield func(time.Time) bool) {
		sched, err := cron.ParseStandard(r.Schedule)
		if r.Schedule == "" || err != nil {
			return
		}
		span := time.Hour
		for end := to; end.After(r.Since); {
			start := end.Add(-span)
			if start.Before(r.Since) {
				start = r.Since
			}
			var times []time.Time
			for t := sched.Next(start); !t.IsZero() && !t.After(end) && len(times) <= most; t = sched.Next(t) {
				times = append(times, t)
			}
			if len(times) > most {
				span /= 2
				continue
			}
			for _, t := range slices.Backward(times) {
				if !r.off(t) && !yield(t) {
					return
				}
			}
			if len(times) < most/4 {
				span *= 2
			}
			end = start
		}
	}
}

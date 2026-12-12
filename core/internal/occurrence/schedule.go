package occurrence

import (
	"errors"
	"iter"
	"slices"
	"time"

	"github.com/robfig/cron/v3"
)

type Schedule string

func (s Schedule) Check() error {
	_, err := cron.ParseStandard(string(s))
	return err
}

var ErrNoFuture = errors.New("no future occurrences")

func (s Schedule) Future(after time.Time) (iter.Seq[time.Time], error) {
	if s == "" {
		return nil, ErrNoFuture
	}
	sched, err := cron.ParseStandard(string(s))
	if err != nil {
		return nil, err
	}
	return func(yield func(time.Time) bool) {
		for t := sched.Next(after); !t.IsZero(); t = sched.Next(t) {
			if !yield(t) {
				return
			}
		}
	}, nil
}

func (s Schedule) Next(routine string, after time.Time) (Expected, error) {
	future, err := s.Future(after)
	if err != nil {
		return Expected{}, err
	}
	for t := range future {
		return expected(routine, OnEvent, t), nil
	}
	return Expected{}, ErrNoFuture
}

func (s Schedule) Latest(routine string, since, to time.Time) (Expected, bool) {
	for e := range (Listening{Schedule: s, Since: since}).Replay(routine, to) {
		return e, true
	}
	return Expected{}, false
}

func expected(routine, origin string, t time.Time) Expected {
	return Expected{At(routine, origin, t).facts}
}

type Listening struct {
	Schedule   Schedule    `json:"schedule"`
	Since      time.Time   `json:"since"`
	Off        []Span      `json:"off,omitempty"`
	Backfilled []time.Time `json:"backfilled,omitempty"`
}

type Span struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to,omitzero"`
}

func (l Listening) off(t time.Time) bool {
	return slices.ContainsFunc(l.Off, func(s Span) bool { return !t.Before(s.From) && (s.To.IsZero() || t.Before(s.To)) })
}

func (l *Listening) Turn(on bool, now time.Time) {
	open := len(l.Off) > 0 && l.Off[len(l.Off)-1].To.IsZero()
	switch {
	case !on && !open:
		l.Off = append(l.Off, Span{From: now})
	case on && open:
		l.Off[len(l.Off)-1].To = now
	}
}

func (l *Listening) Forget(before time.Time) {
	l.Off = slices.DeleteFunc(l.Off, func(sp Span) bool { return !sp.To.IsZero() && sp.To.Before(before) })
}

func (l Listening) Replay(routine string, to time.Time) iter.Seq[Expected] {
	return func(yield func(Expected) bool) {
		backfilled := slices.Clone(l.Backfilled)
		slices.SortFunc(backfilled, func(a, b time.Time) int { return b.Compare(a) })
		backfilled = slices.CompactFunc(backfilled, time.Time.Equal)
		for t := range l.due(to) {
			for ; len(backfilled) > 0 && !backfilled[0].Before(t); backfilled = backfilled[1:] {
				if !backfilled[0].After(to) && !backfilled[0].Equal(t) && !yield(expected(routine, Backfill, backfilled[0])) {
					return
				}
			}
			if !yield(expected(routine, OnEvent, t)) {
				return
			}
		}
		for _, t := range backfilled {
			if !t.After(to) && !yield(expected(routine, Backfill, t)) {
				return
			}
		}
	}
}

func (l Listening) due(to time.Time) iter.Seq[time.Time] {
	const most = 256
	return func(yield func(time.Time) bool) {
		sched, err := cron.ParseStandard(string(l.Schedule))
		if l.Schedule == "" || err != nil {
			return
		}
		span := time.Hour
		for end := to; end.After(l.Since); {
			start := end.Add(-span)
			if start.Before(l.Since) {
				start = l.Since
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
				if !l.off(t) && !yield(t) {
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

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
	_, err := s.parsed()
	return err
}

func (s Schedule) parsed() (cron.Schedule, error) {
	sched, err := cron.ParseStandard(string(s))
	if every, ok := sched.(cron.ConstantDelaySchedule); ok {
		return slots(every.Delay), nil
	}
	return sched, err
}

type slots time.Duration

func (s slots) Next(after time.Time) time.Time {
	_, offset := after.Zone()
	shift := time.Duration(offset) * time.Second
	wall := time.Duration(after.UnixNano()) + shift
	next := (wall/time.Duration(s) + 1) * time.Duration(s)
	return time.Unix(0, int64(next-shift)).In(after.Location())
}

var ErrNoFuture = errors.New("no future occurrences")

func (s Schedule) Future(after time.Time) (iter.Seq[time.Time], error) {
	if s == "" {
		return nil, ErrNoFuture
	}
	sched, err := s.parsed()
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

func (s Schedule) Next(hook string, after time.Time) (Expected, error) {
	future, err := s.Future(after)
	if err != nil {
		return Expected{}, err
	}
	for t := range future {
		return expected(hook, OnEvent, t), nil
	}
	return Expected{}, ErrNoFuture
}

func (s Schedule) Latest(hook string, since, to time.Time) (Expected, bool) {
	for e := range (Listening{Schedule: s, Since: since}).Replay(hook, to) {
		return e, true
	}
	return Expected{}, false
}

func expected(hook, origin string, t time.Time) Expected {
	return Expected{At(hook, origin, t).facts}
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

func (l Listening) Replay(hook string, to time.Time) iter.Seq[Expected] {
	return func(yield func(Expected) bool) {
		backfilled := slices.Clone(l.Backfilled)
		slices.SortFunc(backfilled, func(a, b time.Time) int { return b.Compare(a) })
		backfilled = slices.CompactFunc(backfilled, time.Time.Equal)
		for t := range l.due(to) {
			for ; len(backfilled) > 0 && !backfilled[0].Before(t); backfilled = backfilled[1:] {
				if !backfilled[0].After(to) && !backfilled[0].Equal(t) && !yield(expected(hook, Backfill, backfilled[0])) {
					return
				}
			}
			if !yield(expected(hook, OnEvent, t)) {
				return
			}
		}
		for _, t := range backfilled {
			if !t.After(to) && !yield(expected(hook, Backfill, t)) {
				return
			}
		}
	}
}

func (l Listening) due(to time.Time) iter.Seq[time.Time] {
	const most = 256
	return func(yield func(time.Time) bool) {
		sched, err := l.Schedule.parsed()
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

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
	Schedule Schedule   `json:"schedule"`
	Since    time.Time  `json:"since"`
	Until    *time.Time `json:"until,omitempty"`
}

func (l Listening) Replay(hook string, to time.Time) iter.Seq[Expected] {
	return func(yield func(Expected) bool) {
		for t := range l.due(to) {
			if !yield(expected(hook, OnEvent, t)) {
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
				if !yield(t) {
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

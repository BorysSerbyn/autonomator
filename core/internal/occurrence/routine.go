package occurrence

import (
	"errors"
	"iter"
	"slices"
	"time"

	"github.com/robfig/cron/v3"
)

// Valid says why expr isn't a schedule (5-field cron, local time), if it
// isn't.
func Valid(expr string) error {
	_, err := cron.ParseStandard(expr)
	return err
}

// ErrNoFuture is why there's no occurrence ahead: no schedule (a hook,
// whose occurrences are events that happened, or a routine run by hand),
// or one that never comes round.
var ErrNoFuture = errors.New("no future occurrences")

// Future are the occurrences of the schedule expr after t, oldest first,
// for as long as the caller takes them: ErrNoFuture without one, why
// it isn't a schedule when it isn't.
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

// Next is the schedule expr's next occurrence after t, an error as
// Future's, or ErrNoFuture when it never comes.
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

// Routine is what a routine's occurrences come from: its schedule from
// Since (exclusive), less the spans it was off, and the times backfilled.
type Routine struct {
	Schedule   string      `json:"schedule"`
	Since      time.Time   `json:"since"`
	Off        []Span      `json:"off,omitempty"`
	Backfilled []time.Time `json:"backfilled,omitempty"`
}

// Span is a time it was off, from From to To (zero while it still is).
type Span struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to,omitzero"`
}

// off says whether t is in one of its off spans.
func (r Routine) off(t time.Time) bool {
	return slices.ContainsFunc(r.Off, func(s Span) bool { return !t.Before(s.From) && (s.To.IsZero() || t.Before(s.To)) })
}

// Past are its occurrences at or before to, newest first, for as long as
// the caller takes them: its schedule's after Since while it was on
// (Schedule), and its backfilled ones (Backfill), once each.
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

// scheduled are its schedule's times in (Since, to] while it was on,
// newest first. Cron only steps forward, so it steps through spans before
// to, each holding a bounded number of them, and hands them back newest
// first.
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

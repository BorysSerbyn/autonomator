package occurrence

import "time"

type Trigger struct {
	Schedule  Schedule
	Staleness time.Duration
	Rate      int
	Batch     bool
	Expect    Expectation
}

func (t Trigger) FreshSince(now time.Time) time.Time { return now.Add(-t.Staleness) }

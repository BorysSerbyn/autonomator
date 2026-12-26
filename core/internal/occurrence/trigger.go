package occurrence

import "time"

type Trigger struct {
	Schedule  Schedule
	Staleness time.Duration
	Rate      int
	Batch     bool
	Expect    Expectation
}

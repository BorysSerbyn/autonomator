package update

import (
	"errors"
	"time"
)

const RetryAfter = 24 * time.Hour

type Reading struct {
	At           time.Time
	Latest       string
	Downloadable bool
	Error        string
}

func (r Reading) Err() error {
	if r.Error == "" {
		return nil
	}
	return errors.New(r.Error)
}

type Facts struct {
	Now          time.Time
	Enabled      bool
	Current      string
	Latest       string
	Downloadable bool
	Blocked      string
	Installing   bool
	Failed       string
	FailedAt     time.Time
	Busy         string
	When         func(t, now time.Time) string
}

type AutoPlan struct {
	Install string
	Waiting string
}

func Decide(f Facts) AutoPlan {
	if !f.Enabled || f.Blocked != "" || f.Installing || !Newer(f.Current, f.Latest) {
		return AutoPlan{}
	}
	tag := f.Latest
	switch {
	case !f.Downloadable:
		return AutoPlan{Waiting: tag + " has no download for this computer, so it isn't installed automatically"}
	case f.Failed == tag && f.Now.Sub(f.FailedAt) < RetryAfter:
		return AutoPlan{Waiting: "The update to " + tag + " didn't finish; it's tried again after " + f.When(f.FailedAt.Add(RetryAfter), f.Now)}
	case f.Busy != "":
		return AutoPlan{Waiting: tag + " installs automatically once nothing is running (" + f.Busy + ")"}
	}
	return AutoPlan{Install: tag}
}

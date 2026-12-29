package dispatch

import (
	"context"
	"slices"
)

type Cause struct{ *waiter }

func (d *Dispatcher) NewCause(is any, thenComes Job) Cause {
	return Cause{&waiter{follows: true, is: is, done: make(chan struct{}), over: func() { d.runs.Go(func() { d.Take(thenComes) }) }}}
}

func (c Cause) Is() any { return c.is }

func (c Cause) IsOver() bool {
	select {
	case <-c.done:
		return true
	default:
		return false
	}
}

func (j Job) CausedBy(causes ...Cause) Job {
	j.awaited = slices.Clone(j.awaited)
	for _, c := range causes {
		c.begins(1)
		j.awaited = append(j.awaited, awaiting{waiter: c.waiter})
	}
	return j
}

func (d *Dispatcher) CausesOf(ctx context.Context) []Cause {
	by, _ := d.awaitedBy(ctx)
	return causesIn(by)
}

func causesIn(by []awaiting) (causes []Cause) {
	for _, w := range by {
		if w.is != nil {
			causes = append(causes, Cause{w.waiter})
		}
	}
	return causes
}

package dispatch

import (
	"context"
	"slices"
)

type Cause struct {
	Is any
	waiter
}

func NewCause(is any) *Cause {
	c := &Cause{is, waiter{follows: true, done: make(chan struct{})}}
	c.cause = c
	return c
}

func (j Job) CausedBy(causes ...*Cause) Job {
	j.awaited = slices.Clone(j.awaited)
	for _, c := range causes {
		if c.beginsUnlessOver() {
			j.awaited = append(j.awaited, awaiting{waiter: &c.waiter})
		}
	}
	return j
}

func (c *Cause) beginsUnlessOver() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	select {
	case <-c.done:
		return false
	default:
		c.left++
		return true
	}
}

func (d *Dispatcher) CausesOf(ctx context.Context) []*Cause {
	by, _ := d.awaitedBy(ctx)
	return causesIn(by)
}

func causesIn(by []awaiting) (causes []*Cause) {
	for _, w := range by {
		if w.cause != nil {
			causes = append(causes, w.cause)
		}
	}
	return causes
}

func (d *Dispatcher) OnceNothingIsLeftOf(c *Cause, do func()) {
	d.runs.Go(func() {
		<-c.done
		do()
	})
}

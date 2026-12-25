package engine

import (
	"errors"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/gaps"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func (n *automation) heard(stream string, ev occurrence.Observed, now time.Time, busy bool) []dispatch.Due {
	if t, ticked := occurrence.TickOf(ev); stream == theClock && ticked {
		return n.comesDue(t, busy)
	}
	def := n.runnable()
	if def == nil || !n.hears(stream, ev.Type) || !ev.Reaches(n.name) || n.assess().standing() != active {
		return nil
	}
	if def.Config.Expect.Set() {
		if err := n.g.loop.apply(&expectedHeard{Name: n.name, Expect: def.Config.Expect, At: ev.At}); err != nil {
			logf("%s: couldn't keep that it heard %s: %v", n.name, ev.ID, err)
		}
	}
	return n.offer(def, ev, now)
}

func (n *automation) comesDue(t occurrence.Tick, busy bool) []dispatch.Due {
	dues := n.timesDue(t, busy)
	if busy {
		return dues
	}
	return append(dues, n.nextToCatchUp()...)
}

func (n *automation) leftToDo(now time.Time) []dispatch.Due {
	var dues []dispatch.Due
	if !n.place().Behind.IsZero() {
		dues = n.timesDue(occurrence.Tick{Since: now, At: now}, false)
	}
	return append(dues, n.nextToCatchUp()...)
}

func (n *automation) timesDue(t occurrence.Tick, busy bool) []dispatch.Due {
	l := occurrence.Listener{Name: n.name, Busy: busy, Standing: sync.OnceValue(n.standsWithTheClock), Resumes: sync.OnceValue(n.resumes)}
	def := n.runnable()
	if def != nil {
		l.Trigger, l.Stream = def.Config.Trigger, n.hook.Trigger().Stream
		if def.Config.gapWindow() != 0 {
			l.Keeps = runstatus.MaxGaps
		}
	}
	was := n.place()
	if is, came := l.Hears(t, was); is == was && len(came.Due) == 0 {
		return nil
	}
	c := &tickHeard{of: n, listener: l, tick: t}
	if err := n.g.loop.apply(c); err != nil {
		logf("%s: could not open the times it came due: %v", n.name, err)
	}
	var dues []dispatch.Due
	for _, occ := range c.came.Due {
		due := dueOf(def.Config, occ)
		if late, stale := occ.Stale(t.At, due.Staleness); stale {
			n.missed(def, due, late)
		} else {
			dues = append(dues, due)
		}
	}
	return dues
}

func (n *automation) standsWithTheClock() occurrence.Standing {
	if !n.enabled() {
		return occurrence.Off
	}
	switch n.assess().standing() {
	case active:
		return occurrence.Ready
	case stalled:
		return occurrence.Held
	}
	return occurrence.Off
}

func (n *automation) resumes() time.Time {
	since := n.place().Listening.Since
	last, ok, err := n.hook.runs.NewestSince(since, func(e history.Entry) bool { return e.Origin == occurrence.StoredClock && e.For != nil })
	if err != nil {
		logf("%s: its runs since %s can't all be read, for the times it missed: %v", n.name, since.Format(time.RFC3339), err)
	}
	if !ok {
		return since
	}
	return occurrence.Later(since, *last.For)
}

type tickHeard struct {
	of       *automation
	listener occurrence.Listener
	tick     occurrence.Tick
	came     occurrence.CameDue
}

func (c *tickHeard) apply(*graph) (effect, error) {
	is, came := c.listener.Hears(c.tick, c.of.place())
	c.came = came
	c.of.moveTo(is)
	did := bookkeeping(c.of)
	var errs []error
	for _, at := range came.NotRun {
		did.shown = true
		errs = append(errs, c.of.gaps.Opened(gaps.Missed(at, occurrence.StoredClock)))
	}
	return did, errors.Join(errs...)
}

type expectedHeard struct {
	Name   string
	Expect occurrence.Expectation
	At     time.Time
}

func (c *expectedHeard) apply(g *graph) (effect, error) {
	n, err := g.automationNamed(c.Name)
	if err != nil {
		return effect{}, err
	}
	is, first := n.place().Heeds(c.Name, c.Expect, c.At)
	if !first {
		return effect{}, nil
	}
	n.moveTo(is)
	return bookkeeping(n), nil
}

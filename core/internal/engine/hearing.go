package engine

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/gaps"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func (n *automation) comesDue(evs []occurrence.Observed, busy bool) (dues []dispatch.Due) {
	for _, ev := range evs {
		if t, ticked := occurrence.TickOf(ev); ev.Stream == theClock && ticked {
			dues = append(dues, n.onTick(t, busy || len(dues) > 0)...)
		} else {
			dues = append(dues, n.onEvent(ev, time.Now())...)
		}
	}
	return dues
}

func (n *automation) onEvent(ev occurrence.Observed, now time.Time) []dispatch.Due {
	def := n.runnable()
	if def == nil || n.standing() != occurrence.Ready {
		return nil
	}
	return n.offer(def, ev, now)
}

func (n *automation) onTick(t occurrence.Tick, busy bool) (dues []dispatch.Due) {
	l := n.listener()
	if _, due := l.Hears(t, n.place()); len(due) > 0 {
		def := n.runnable()
		for _, occ := range due {
			dues = append(dues, dueOf(def.Config, occ))
		}
	}
	if busy {
		return dues
	}
	return append(dues, n.nextToCatchUp()...)
}

func (n *automation) listener() occurrence.Listener {
	l := occurrence.Listener{Name: n.name, Standing: sync.OnceValue(n.standing), Resumes: n.resumes, Recorded: n.recorded}
	if def := n.runnable(); def != nil {
		l.Trigger = def.Config.Trigger
		if def.On != nil {
			l.Stream = def.On.Stream
		}
		if def.Config.gapWindow() != 0 {
			l.Keeps = runstatus.MaxGaps
		}
	}
	return l
}

func (n *automation) resumes(since time.Time) time.Time {
	last, ok, err := n.automator.runs.NewestSince(since, func(e history.Entry) bool { return e.Origin == occurrence.StoredClock && e.For != nil })
	if err != nil {
		logf("%s: its runs since %s can't all be read, for the times it missed: %v", n.name, since.Format(time.RFC3339), err)
	}
	if !ok {
		return since
	}
	return occurrence.Later(since, *last.For)
}

func (n *automation) recorded(missed occurrence.Observed, opened time.Time) bool {
	since, err := n.automator.runs.From(opened)
	if err != nil {
		logf("%s: its runs since %s can't all be read, for what it was told it missed: %v", n.name, opened.Format(time.RFC3339), err)
	}
	return slices.ContainsFunc(since, func(e history.Entry) bool {
		return slices.ContainsFunc(e.Events, func(ev occurrence.Observed) bool { return ev.Stream == missed.Stream && ev.ID == missed.ID })
	})
}

func (n *automation) movesItsPlace() []fromOutside {
	on := []fromOutside{onStream(theClock).onlyWhile(n.hasAPlace).bringing(func(ev occurrence.Observed) bool {
		return n.movedBy(ev, n.listener()) != n.place()
	})}
	if def := n.runnable(); def != nil && def.On != nil && def.Config.Expect.Set() {
		on = append(on, fromOutside{Stream: def.On.Stream, Event: def.On.Type})
	}
	return on
}

func (n *automation) hasAPlace() bool {
	def := n.runnable()
	return def != nil && (def.Config.Schedule != "" || def.Config.Expect.Set()) || n.place() != occurrence.Place{}
}

func (n *automation) movedBy(ev occurrence.Observed, l occurrence.Listener) occurrence.Place {
	is := n.place()
	if t, ticked := occurrence.TickOf(ev); ev.Stream == theClock && ticked {
		is, _ = l.Hears(t, is)
	} else if l.Trigger.Expect.Set() && l.Standing() == occurrence.Ready {
		is = is.Heeds(n.name, l.Trigger.Expect, ev.At)
	}
	return is
}

func (n *automation) keepsItsPlace(_ context.Context, _ *App, d dispatch.Due) (ownChange[*automation], error) {
	l := n.listener()
	return func(n *automation) (moved bool, _ error) {
		for _, ev := range d.Occurrence.Observed() {
			if is := n.movedBy(ev, l); is != n.place() {
				moved = true
				n.moveTo(is)
			}
		}
		return moved, nil
	}, nil
}

func (n *automation) file(e history.Entry) (history.Entry, effect, error) {
	did, gapped := n.noted(e)
	filed, err := n.automator.file(e)
	return filed, did, errors.Join(gapped, err)
}

func (n *automation) noted(e history.Entry) (effect, error) {
	var errs []error
	was, is := n.place(), n.place()
	switch {
	case e.Origin == occurrence.StoredClock && e.For != nil:
		var passed []time.Time
		is, passed = n.listener().FiledTime(*e.For, is)
		for _, at := range passed {
			errs = append(errs, n.gaps.Opened(gaps.Missed(at, occurrence.StoredClock)))
		}
	case e.Origin == occurrence.OnEvent:
		is = is.FiledEvents(e.Events)
	}
	if is == was {
		return effect{}, nil
	}
	n.moveTo(is)
	did := bookkeeping(n)
	did.shown = len(errs) > 0
	return did, errors.Join(errs...)
}

type passedOver struct{ occ occurrence.Actual }

func (c *passedOver) apply(g *graph) (effect, error) {
	n, err := g.automationNamed(c.occ.Hook())
	if err != nil {
		return effect{}, err
	}
	did, err := n.noted(entryFor(c.occ, runstatus.Run{}))
	return did.and(n.filed(err)), nil
}

func (n *automation) passesOver(occ occurrence.Actual) {
	if err := n.g.writer.apply(&passedOver{occ}); err != nil {
		logf("%s: couldn't note that it passed over %s: %v", n.name, occ.ID(), err)
	}
}

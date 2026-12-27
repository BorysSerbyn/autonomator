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

func (n *automation) comesDue(evs []occurrence.Observed) (why []occurrence.Actual) {
	for _, ev := range evs {
		t, ticked := occurrence.TickOf(ev)
		switch {
		case ev.Stream == whatsAskedFor:
			why = append(why, n.asked(ev))
		case ev.Stream == theClock && ticked:
			_, due := n.listener().Hears(t, n.place())
			why = append(why, due...)
		default:
			why = append(why, n.onEvent(ev, time.Now())...)
		}
	}
	return why
}

func (n *automation) onEvent(ev occurrence.Observed, now time.Time) []occurrence.Actual {
	def := n.runnable()
	if def == nil || n.standing() != occurrence.Ready {
		return nil
	}
	return n.offer(def, ev, now)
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
	return n.keepsTime() || n.place() != occurrence.Place{}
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

func (n *automation) keepsItsPlace(_ context.Context, _ *App, j dispatch.Job) (ownChange[*automation], error) {
	l := n.listener()
	return func(n *automation) error {
		for _, ev := range j.Why.Observed() {
			n.moveTo(n.movedBy(ev, l))
		}
		return nil
	}, nil
}

func (n *automation) file(e history.Entry) (history.Entry, error) {
	gapped := n.noted(e)
	filed, err := n.automator.file(e)
	return filed, errors.Join(gapped, err)
}

func (n *automation) noted(e history.Entry) error {
	var errs []error
	is := n.place()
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
	n.moveTo(is)
	return errors.Join(errs...)
}

type passedOver struct{ occ occurrence.Actual }

func (c *passedOver) apply(g *graph) error {
	n, err := g.automationNamed(c.occ.Hook())
	if err != nil {
		return err
	}
	n.filed(n.noted(entryFor(c.occ, runstatus.Run{})))
	return nil
}

func (n *automation) passesOver(occ occurrence.Actual) {
	if err := n.g.writer.apply(&passedOver{occ}); err != nil {
		logf("%s: couldn't note that it passed over %s: %v", n.name, occ.ID(), err)
	}
}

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

func (n *automation) comesDue(ev occurrence.Observed) (why occurrence.Actual, due bool) {
	t, ticked := occurrence.TickOf(ev)
	switch {
	case ev.Stream == whatsAskedFor:
		return n.asked(ev), true
	case ev.Stream == theClock && ticked:
		_, why = n.listener().Hears(t, n.place())
		return why, !why.Empty()
	}
	why = occurrence.Of(n.name, occurrence.OnEvent, ev)
	return why, n.standing() == occurrence.Ready && n.stopped(why) == ""
}

func (n *automation) stopped(occ occurrence.Actual) string {
	if occ.Origin() != occurrence.OnEvent {
		return ""
	}
	if !n.enabled() {
		return "it's paused"
	}
	if n.streamPaused() {
		return "paused"
	}
	return ""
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

func (n *automation) asked(ev occurrence.Observed) occurrence.Actual {
	if gap, is := ev.Data[theGap].(runstatus.Gap); is {
		return occurrence.Of(n.name, catchingUpOn(gap), ev)
	}
	return occurrence.Of(n.name, occurrence.Manual, ev)
}

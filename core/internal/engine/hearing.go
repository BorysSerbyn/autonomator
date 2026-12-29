package engine

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/gaps"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func (n *automation) comesDue(ev occurrence.Observed) (j dispatch.Job, due bool) {
	t, ticked := occurrence.TickOf(ev)
	switch {
	case ev.Stream == whatsAskedFor:
		return jobAsked(ev), true
	case ev.Stream == theClock && ticked:
		why := n.listener().Hears(t, n.place()).Due
		return dispatch.Job{Why: why}, !why.Empty()
	}
	return dispatch.Job{Why: occurrence.Of(n.name, occurrence.OnEvent, ev)}, true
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

func (n *automation) movesItsPlace(def *automationDefinition) []fromOutside {
	on := []fromOutside{onStream(theClock).onlyWhile(evaluating.Of2(&n.definition, &n.clockPlace, hasAPlace)).bringing(func(ev occurrence.Observed) bool {
		return n.movedBy(ev, n.listener()).Place != n.place()
	})}
	if def.runs() && def.On != nil && def.Config.Expect.Set() {
		on = append(on, fromOutside{Stream: def.On.Stream, Event: def.On.Type})
	}
	return on
}

func hasAPlace(def *automationDefinition, place *occurrence.Place) bool {
	return keepsTime(def) || place != nil && *place != occurrence.Place{}
}

func (n *automation) movedBy(ev occurrence.Observed, l occurrence.Listener) occurrence.Heard {
	is := n.place()
	if t, ticked := occurrence.TickOf(ev); ev.Stream == theClock && ticked {
		return l.Hears(t, is)
	} else if l.Trigger.Expect.Set() && l.Standing() == occurrence.Ready {
		is = is.Heeds(n.name, l.Trigger.Expect, ev.At)
	}
	return occurrence.Heard{Place: is}
}

func (n *automation) keepsItsPlace(_ context.Context, _ *App, j dispatch.Job) (ownChange[*automation], error) {
	l := n.listener()
	return func(n *automation) error {
		for _, ev := range j.Why.Observed() {
			is := n.movedBy(ev, l)
			n.filed(n.passes(is.Passed))
			n.moveTo(is.Place)
		}
		return nil
	}, nil
}

func (n *automation) file(e history.Entry) (history.Entry, error) {
	errs := []error{n.noted(e)}
	e, isNew := n.automator.named(e)
	switch aTime := e.Origin == occurrence.StoredClock && e.For != nil; {
	case !stillOpen(e.Run):
		errs = append(errs, n.gapRan(e.Run))
	case aTime && e.Outcome == runstatus.OutcomeQueued:
		_, err := n.waits.AddTime(*e.For, e.StartedAt)
		errs = append(errs, err)
	}
	filed, err := n.automator.put(e, isNew)
	if !hasYetToBegin(e.Run) && (err == nil || e.FinishedAt != nil) && (e.Origin == occurrence.OnEvent || e.Origin == occurrence.StoredClock) {
		err = errors.Join(err, n.waits.Over(e.Occurrence))
	}
	return filed, errors.Join(append(errs, err)...)
}

func (n *automation) noted(e history.Entry) error {
	var err error
	is := n.place()
	switch {
	case e.Origin == occurrence.StoredClock && e.For != nil:
		var passed []time.Time
		is, passed = n.listener().FiledTime(*e.For, is)
		err = n.passes(passed)
	case e.Origin == occurrence.OnEvent:
		is = is.FiledEvents(e.Events)
	}
	n.moveTo(is)
	return err
}

func (n *automation) passes(times []time.Time) error {
	var errs []error
	for _, at := range times {
		errs = append(errs, n.gaps.Opened(gaps.Missed(at, occurrence.StoredClock)))
	}
	return errors.Join(errs...)
}

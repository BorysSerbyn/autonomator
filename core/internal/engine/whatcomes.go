package engine

import (
	"cmp"
	"context"
	"errors"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/mainloop"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/todo"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func (n *toDoList) hearsWhatComes(def *automationDefinition) []fromOutside {
	on := []fromOutside{onStream(theClock).onlyWhile(evaluating.Of2(n.itsDefinition(), &n.place, hasAPlace)).bringing(func(ev occurrence.Observed) bool {
		is := n.hears(ev, n.listener())
		return is.Place != n.isAt() || !is.Due.Empty()
	})}
	if def.runs() && def.On != nil {
		on = append(on, fromOutside{Stream: def.On.Stream, Event: def.On.Type, For: n.name, takes: n.takes})
	}
	return on
}

func (n *toDoList) itsDefinition() evaluating.Input[*automationDefinition] {
	return evaluating.State(partOf(automationKey+n.name, "definition"), func() *automationDefinition {
		if of := n.whose(); of != nil {
			return of.definition.Load()
		}
		return nil
	})
}

func hasAPlace(def *automationDefinition, place *occurrence.Place) bool {
	return keepsTime(def) || place != nil && *place != occurrence.Place{}
}

func (n *toDoList) listener() occurrence.Listener {
	of := n.whose()
	if of == nil {
		return occurrence.Listener{Name: n.name, Listens: func() bool { return false }}
	}
	l := occurrence.Listener{Name: n.name, Listens: sync.OnceValue(of.listens), Resumes: n.resumes(of), Recorded: n.recorded(of)}
	if def := of.runnable(); def != nil {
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

func (n *toDoList) resumes(of *automation) func(since time.Time) time.Time {
	return func(since time.Time) time.Time { return n.itsLastTime(of, since) }
}

func (n *toDoList) itsLastTime(of *automation, since time.Time) time.Time {
	last, ran, err := of.history().runs.NewestSince(since, isATimesRun)
	if err != nil {
		logf("%s: its runs since %s can't all be read, for the times it missed: %v", n.name, since.Format(time.RFC3339), err)
	}
	if ran {
		since = occurrence.Later(since, *last.For)
	}
	for _, r := range of.itsJobs() {
		if isATimesRun(*r) {
			since = occurrence.Later(since, *r.For)
		}
	}
	for _, i := range n.items.Waiting() {
		if i.Time != nil {
			since = occurrence.Later(since, *i.Time)
		}
	}
	return since
}

func (n *toDoList) recorded(of *automation) func(missed occurrence.Observed, opened time.Time) bool {
	return func(missed occurrence.Observed, opened time.Time) bool {
		has := n.items.Holds(todo.ForEvent(missed, opened))
		err := of.ranSince(opened, func(e *history.Entry) {
			has = has || e.Names(missed)
		})
		if err != nil {
			logf("%s: its runs since %s can't all be read, for what it was told it missed: %v", n.name, opened.Format(time.RFC3339), err)
		}
		return has
	}
}

func (n *toDoList) hears(ev occurrence.Observed, l occurrence.Listener) occurrence.Heard {
	is := n.isAt()
	if t, ticked := occurrence.TickOf(ev); ev.Stream == theClock && ticked {
		return l.Hears(t, is)
	}
	if l.Trigger.Expect.Set() && l.Listens() {
		is = is.Heeds(n.name, l.Trigger.Expect, ev.At)
	}
	return occurrence.Heard{Place: is, Due: occurrence.Of(n.name, occurrence.OnEvent, ev)}
}

func (n *toDoList) takesInWhatComes(_ context.Context, _ *App, by mainloop.Fired) (ownChange[*toDoList], error) {
	l := n.listener()
	return func(n *toDoList) error {
		of := n.whose()
		if of == nil {
			return nil
		}
		var errs []error
		for _, ev := range by.Observed {
			errs = append(errs, n.takesIn(ev, of, l))
		}
		err := errors.Join(errs...)
		if n.filed(err); err != nil {
			return saidByItsThing{err}
		}
		return nil
	}, nil
}

func (n *toDoList) takesIn(ev occurrence.Observed, of *automation, l occurrence.Listener) error {
	is := n.hears(ev, l)
	n.moveTo(is.Place)
	if is.Due.Empty() || ev.Stream != theClock && !n.isFor(ev, of) {
		return nil
	}
	return n.takesOn(is.Due, cmp.Or(ev.Heard, time.Now()), of, l)
}

func (n *toDoList) takes(ev occurrence.Observed) bool { return n.whose() != nil && n.whose().takes(ev) }

func (n *automation) takes(ev occurrence.Observed) bool {
	rd, heardAt := n.assess(), ev.Heard
	if rd.off() != "" {
		return false
	}
	if heardAt.IsZero() {
		heardAt = time.Now()
	}
	what := occurrence.Of(n.name, occurrence.OnEvent, ev)
	if late, stale := what.Stale(heardAt, rd.Config.Staleness); stale && !rd.Config.StandsAlone {
		log, _ := what.MissedText(late)
		logf("%s: %s", n.name, log)
		return false
	}
	return true
}

func (n *toDoList) isFor(ev occurrence.Observed, of *automation) bool {
	is, logged := n.g.streamLog(ev.Stream).IsFor(ev.ID, n.name)
	return is || !logged && of.takes(ev)
}

func (n *toDoList) misses(times []time.Time) error {
	var errs []error
	for _, at := range times {
		errs = append(errs, n.items.Add(todo.Missed(at, time.Now(), occurrence.StoredClock)))
	}
	return errors.Join(errs...)
}

func (n *toDoList) takesOn(due occurrence.Actual, heardAt time.Time, of *automation, l occurrence.Listener) error {
	if due.IsATime() {
		return n.takesOnTheTime(due.At(), heardAt, of, l)
	}
	if err := n.takesOnTheEvent(todo.ForEvent(due.Observed()[0], heardAt), of, l.Trigger.Batch); err != nil {
		return err
	}
	n.moveTo(n.isAt().FiledEvents(due.Observed()))
	return nil
}

func (n *toDoList) takesOnTheEvent(i todo.Item, of *automation, inBatches bool) error {
	if left, _ := of.leftOf(i); left.IsOver() || n.items.Holds(i) {
		return nil
	}
	if last, waits := n.items.NewestForEvents(); inBatches && waits && !of.hadItsTurn(last) {
		return n.items.Grow(last, i.Events[0])
	}
	return n.items.Add(i)
}

func (n *toDoList) takesOnTheTime(at, heardAt time.Time, of *automation, l occurrence.Listener) error {
	is, passed := l.FiledTime(at, n.isAt())
	if err := errors.Join(n.misses(passed), n.items.Add(todo.ForTime(at, heardAt))); err != nil {
		return err
	}
	n.moveTo(is)
	return n.replacesWhatWaits(at, of, l.Keeps > 0)
}

func (n *toDoList) replacesWhatWaits(by time.Time, of *automation, eachCounts bool) error {
	var errs []error
	first := true
	for _, i := range n.items.Waiting() {
		if i.Time == nil || !i.Time.Before(by) || of.hadItsTurn(i) {
			continue
		}
		if first && !of.runsSomethingBut(i) {
			first = false
			continue
		}
		errs = append(errs, n.items.Passed(i, eachCounts))
	}
	return errors.Join(errs...)
}

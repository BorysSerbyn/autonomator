package engine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/todo"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type settled struct {
	todo.Item
	by []history.Entry
}

func (n *toDoList) whatRan() (all []settled) {
	of := n.whose()
	if of == nil {
		return nil
	}
	from, recent := time.Now(), time.Now().Add(-rateWindow)
	for _, i := range n.items.Unsettled() {
		all = append(all, settled{Item: i})
		if i.Due() {
			from = occurrence.Earlier(from, i.DueSince())
		}
	}
	if len(all) == 0 {
		return nil
	}
	look := func(e *history.Entry) {
		if !e.Ended() {
			return
		}
		for at := range all {
			is := &all[at]
			if ran, _ := is.RanIn(e); !ran.IsOver() && (is.Waits() || of.eachRunCounts(e.Run)) {
				is.by = append(is.by, *e)
			}
		}
	}
	its := of.history()
	if its.cantBeSaved() {
		for _, e := range of.runsNow() {
			look(e)
		}
	}
	if from.After(recent) {
		its.runs.EachKept(look)
	} else if err := its.runs.Since(from, look); err != nil {
		logf("%s: what it ran of what it had to can't all be read: %v", n.name, err)
	}
	return all
}

func (n *automation) eachRunCounts(run runstatus.Run) bool {
	_, alone := n.standsAlone()
	return alone || n.runnable() == nil || occurrence.CatchesUp(run.Origin)
}

func (n *toDoList) settlesWhatRan(_ context.Context, _ *App, again tryAgain) (ownChange[*toDoList], error) {
	if n.isLeftOver() {
		return func(n *toDoList) error { return n.empties() }, nil
	}
	ran := false
	for _, is := range n.whatRan() {
		ran = ran || len(is.by) > 0
	}
	if !ran {
		return nil, nil
	}
	return func(n *toDoList) error {
		var errs []error
		for _, is := range n.whatRan() {
			errs = append(errs, n.settles(is, n.whose()))
		}
		err := errors.Join(errs...)
		if n.filed(err); err != nil {
			again(fileAgain)
		}
		return nil
	}, nil
}

func (n *toDoList) isLeftOver() bool { return n.g.isGone(automationKey + n.name) }

func (n *toDoList) empties() error {
	n.moveTo(occurrence.Place{})
	return n.items.DropAll()
}

func (n *toDoList) settles(is settled, of *automation) error {
	i := is.Item
	for _, e := range is.by {
		if ran, _ := i.RanIn(&e); ran.IsOver() {
			continue
		}
		var err error
		if i, err = n.items.Ran(i, &e, of.eachRunCounts(e.Run)); err != nil {
			return err
		}
	}
	return nil
}

func (n *toDoList) asksForWhatsDue(*App) task {
	of := n.whose()
	if of == nil || of.history().cantBeSaved() {
		return task{}
	}
	next, _ := n.next(of)
	if next.IsOver() {
		return task{}
	}
	return task{do: func(ctx context.Context) error {
		n.g.heard(ctx, whatsAskedFor, askingFor(n.name, next))
		return nil
	}}
}

func (n *toDoList) next(of *automation) (left todo.Item, unread error) {
	for _, i := range n.items.Due() {
		if left, unread = of.leftOf(i); !left.IsOver() {
			return left, unread
		}
	}
	return todo.Item{}, nil
}

func (n *toDoList) endsItsCatchUp(*App) task {
	c, of := n.items.CatchingUp(), n.whose()
	if c == nil || of == nil || c.Left > 0 && (!of.TakenIn() || of.runnable() != nil) {
		return task{}
	}
	return task{noting: &catchUpEnded{Name: n.name}}
}

type catchUpEnded struct {
	Name    string
	Stopped bool
}

func (c *catchUpEnded) apply(g *graph) error {
	n := g.automation(c.Name)
	if n == nil {
		return nil
	}
	its := n.toDo().items
	was := its.CatchingUp()
	if was == nil {
		return nil
	}
	if err := its.EndCatchUp(); err != nil {
		return err
	}
	return n.catchUpNotice(*was, c.Stopped).apply(g)
}

func (n *automation) catchUpNotice(c runstatus.CatchingUp, stopped bool) Notification {
	took := c.Done + c.Failed + c.Left
	title := fmt.Sprintf("Caught up %d of %d", c.Done, took)
	if stopped {
		title = fmt.Sprintf("Stopped: caught up %d of %d, %d not run", c.Done, took, c.Left)
	}
	if c.Failed > 0 {
		title += fmt.Sprintf("; %d failed", c.Failed)
	}
	return Notification{Notice: reporters.Notice{Notification: notifications.Notification{Source: notifications.SourceSystem, Title: n.name + ": " + title,
		Body: runstatus.GapCount(len(n.toDo().openGaps(time.Now()))) + " gaps left.", Target: runstatus.Target{Hook: n.name, Section: n.section(), Gaps: true}}}}
}

func (n *toDoList) prune(context.Context, *App, tryAgain) (ownChange[*toDoList], error) {
	if n.isLeftOver() {
		return func(n *toDoList) error { return n.empties() }, nil
	}
	of := n.whose()
	if of == nil {
		return nil, nil
	}
	var stale []string
	var err error
	if def := of.runnable(); def != nil {
		stale, err = n.items.Stale(time.Now().Add(-def.Config.gapWindow()))
	}
	was := n.isAt()
	is := was.PastItsRuns(n.resumes(of))
	if len(stale) == 0 && (is.Listening == nil || is.Listening.Since.Equal(was.Listening.Since)) {
		return nil, err
	}
	return func(n *toDoList) error {
		n.moveTo(n.isAt().PastItsRuns(n.resumes(of)))
		return n.items.Drop(stale...)
	}, err
}

package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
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
		for _, e := range of.unwritten.Load().each() {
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

func (n *toDoList) asksForWhatsDue(*App) toOutside {
	of := n.whose()
	if of == nil || of.history().cantBeSaved() {
		return toOutside{}
	}
	next, _ := n.next(of)
	if next.IsOver() {
		return toOutside{}
	}
	return doing(func(ctx context.Context) error {
		n.g.heard(ctx, whatsAskedFor, askingFor(n.name, next))
		return nil
	})
}

func (n *toDoList) next(of *automation) (left todo.Item, unread error) {
	for _, i := range n.items.Due() {
		if left, unread = of.leftOf(i); !left.IsOver() {
			return left, unread
		}
	}
	return todo.Item{}, nil
}

func (n *toDoList) endsItsCatchUp(context.Context, *App, tryAgain) (ownChange[*toDoList], error) {
	c, of := n.items.CatchingUp(), n.whose()
	if c == nil || of == nil || c.Left > 0 && (!of.TakenIn() || of.runnable() != nil) {
		return nil, nil
	}
	return func(n *toDoList) error { return n.endsCatchUp(false) }, nil
}

type catchUpEnded struct {
	Name    string
	Stopped bool
}

func (c *catchUpEnded) apply(g *graph) error {
	if g.automation(c.Name) == nil {
		return nil
	}
	return g.toDo(c.Name).endsCatchUp(c.Stopped)
}

type caughtUp struct {
	runstatus.CatchingUp
	stopped bool
	at      time.Time
}

func (n *toDoList) endsCatchUp(stopped bool) error {
	was := n.items.CatchingUp()
	if was == nil {
		return nil
	}
	if err := n.items.EndCatchUp(); err != nil {
		return err
	}
	return n.caughtUp.holds(caughtUp{*was, stopped, time.Now()})
}

func isAToDoList(key string) bool { return strings.HasPrefix(key, toDoKey) }

func saysHowCatchUpsWent(_ context.Context, a *App, _ tryAgain) (ownChange[*notifyTool], error) {
	var toldUntil time.Time
	if at := a.graph.notifyTool().toldOfCatchUps.Load(); at != nil {
		toldUntil = *at
	}
	var told []reporters.Notice
	latest := toldUntil
	for n := range all[*toDoList](a.graph) {
		is, of := n.caughtUp.Load(), n.whose()
		if is != nil && of != nil && is.at.After(toldUntil) {
			told, latest = append(told, of.catchUpNotice(*is).notified().Notice), occurrence.Later(latest, is.at)
		}
	}
	if len(told) == 0 {
		return nil, nil
	}
	return func(n *notifyTool) error { return errors.Join(n.files(told), n.toldOfCatchUps.holds(latest)) }, nil
}

func (n *automation) catchUpNotice(c caughtUp) Notification {
	took := c.Done + c.Failed + c.Left
	title := fmt.Sprintf("Caught up %d of %d", c.Done, took)
	if c.stopped {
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

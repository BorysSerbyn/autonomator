package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func (n *automation) canStart(ctx context.Context, hurries bool) error {
	why := n.whatKeepsItFromRunning()
	if len(why) > 0 || !n.knowsItsModel() {
		n.goesThroughItsLoops(ctx, hurries)
		why = n.whatKeepsItFromRunning()
	}
	switch red := statustree.DeepestRed(statusesBelow(n)...); {
	case ctx.Err() != nil:
		return ctx.Err()
	case red != nil:
		return red.Red().Err()
	case len(why) > 0:
		return why[0].Err()
	}
	return nil
}

func (n *automation) whatKeepsItFromRunning() []problem.Problem {
	why := n.assess().keepsItFromRunning()
	if unread := n.unread(); len(why) == 0 && unread != nil {
		return []problem.Problem{{What: said.TextOf(unread), Severity: problem.Error}}
	}
	return why
}

func (n *automation) unread() error {
	if n.folderUnchecked() {
		return fmt.Errorf("its folder %s %s", n.folder(), noAnswer)
	}
	return needsAre(n, n.runNeeds(), isChecked)
}

type notStarted struct {
	of  *automation
	run history.Entry
}

func (c *notStarted) apply(g *graph) error {
	c.of.forgetsRuns(func(u *unwrittenRun) bool { return u.ID == c.run.ID })
	if c.run.Counted {
		c.of.keptBack.Store(new(append(c.of.keptBackSince(time.Now().Add(-rateWindow)), c.run.StartedAt)))
	}
	err := c.of.toDo().letsPass(c.run, c.of)
	red := statustree.DeepestRed(statusesBelow(c.of)...)
	if red == nil || !red.Red().Setup || g.notifyTool().told().Red(red.Of.Key()) {
		return err
	}
	return errors.Join(err, Notification{reporters.RedNotice(red.Of.Key(), red.Red().Reason(), time.Now())}.apply(g))
}

func (n *automation) keptBackSince(from time.Time) (at []time.Time) {
	if kept := n.keptBack.Load(); kept != nil {
		at = slices.DeleteFunc(slices.Clone(*kept), func(t time.Time) bool { return !t.After(from) })
	}
	return at
}

func (n *toDoList) letsPass(run history.Entry, of *automation) error {
	switch {
	case run.Origin == occurrence.Manual:
		return nil
	case occurrence.CatchesUp(run.Origin):
		return (&catchUpEnded{Name: of.name, Stopped: true}).apply(n.g)
	}
	run.ID = ""
	var errs []error
	for _, i := range n.items.Waiting() {
		errs = append(errs, n.settles(settled{i, []history.Entry{run}}, of))
	}
	return errors.Join(errs...)
}

func (n *automation) goesThroughItsLoops(ctx context.Context, hurries bool) {
	var checks, sensors, controllers []Hook
	var actuators [][]Hook
	add := func(to *[]Hook, hooks ...Hook) {
		for _, h := range hooks {
			if h != nil && h.inForce() && !slices.Contains(checks, h) {
				*to = append(*to, h)
			}
		}
	}
	for of := range withAllBelow(n) {
		add(&checks, of.check())
		add(&sensors, of.tendedBy().sensors...)
		add(&controllers, of.tendedBy().controllers...)
		for i, h := range of.tendedBy().actuators {
			if i == len(actuators) {
				actuators = append(actuators, nil)
			}
			if hurries || !n.g.disp.GoesLater(h.Name()) {
				add(&actuators[i], h)
			}
		}
	}
	for _, hooks := range append([][]Hook{checks, sensors, controllers}, actuators...) {
		_ = n.g.run(ctx, hooks...)
	}
}

func claimFor(ns []need, by statustree.Node, holds bool) *appsClaimed {
	c := &appsClaimed{by: by}
	for _, n := range ns {
		if e, is := n.to.(*ExternalApp); is && !n.off {
			c.use = append(c.use, e)
		} else if is && holds {
			c.hold = append(c.hold, e)
		}
	}
	return c
}

var ErrStopped = errors.New("stopped on request")

var stoppedWhileWaiting = said.T("stopped on request (", said.Cmd("stop"), ") while waiting for its turn").String()

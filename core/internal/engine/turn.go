package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type runsHooks func(ctx context.Context, hooks ...Hook) error

func onlyLooks(context.Context, ...Hook) error { return nil }

type wontStart struct{ because []problem.Problem }

func (w wontStart) Error() string { return w.Unwrap().Error() }

func (w wontStart) Unwrap() error { return w.because[len(w.because)-1].Err() }

func (n *automation) isReady() bool {
	return len(n.assess().keepsItFromRunning()) == 0 && n.knowsItsModel()
}

func (n *automation) canStart(ctx context.Context, acts runsHooks) error {
	if !n.isReady() {
		n.looksAgain(ctx, acts)
	}
	why := n.assess().keepsItFromRunning()
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case len(why) > 0:
		return wontStart{why}
	}
	return nil
}

type notStarted struct {
	run     *automationRun
	why     string
	because []problem.Problem
}

func (c *notStarted) apply(g *graph) error {
	c.run.shownNoMore()
	errs := []error{c.run.n.toDo().letsPass(c.run.live(droppedRun(c.run.queuedAt, c.why)), c.run.n)}
	if c.run.occ.Origin() == occurrence.OnEvent {
		for _, ev := range c.run.occ.Observed() {
			errs = append(errs, g.streamLog(ev.Stream).WaitsNoMore(ev.ID, c.run.n.name))
		}
	}
	for _, p := range c.because {
		if p.Quiet || p.Failed != nil {
			continue
		}
		broken := whatsBroken(p)
		if key := broken.On.(statustree.Node).Key(); !g.notifyTool().told().Red(key) {
			errs = append(errs, Notification{reporters.RedNotice(key, broken.Reason(), time.Now())}.apply(g))
		}
	}
	return errors.Join(errs...)
}

func whatsBroken(p problem.Problem) problem.Problem {
	if p.HidesBelow {
		if red := statustree.DeepestRed(statusNow(p.On.(statustree.Node))); red != nil {
			return *red.Red()
		}
	}
	return p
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

func (n *automation) looksAgain(ctx context.Context, acts runsHooks) {
	var checks, sensors, controllers, actuators []Hook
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
		add(&actuators, of.tendedBy().actuators...)
	}
	for _, hooks := range [][]Hook{checks, sensors, controllers} {
		_ = n.g.run(ctx, hooks...)
	}
	_ = acts(ctx, actuators...)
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

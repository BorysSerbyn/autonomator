package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type wontStart struct{ because []problem.Problem }

func (w wontStart) Error() string { return w.Unwrap().Error() }

func (w wontStart) Unwrap() error { return w.because[len(w.because)-1].Err() }

func (n *automation) isReady() bool {
	return len(n.assess().keepsItFromRunning()) == 0 && n.knowsItsModel()
}

func (n *automation) canStart() error {
	if why := n.assess().keepsItFromRunning(); len(why) > 0 {
		return wontStart{why}
	}
	return nil
}

type notStarted struct {
	run     *automationRun
	because []problem.Problem
}

func (c *notStarted) apply(g *graph) error {
	c.run.shownNoMore()
	var errs []error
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

func (n *automation) looksFirst(ctx context.Context) {
	if !n.isReady() {
		_ = errors.Join(n.g.followsForAMinute(ctx, lookedAt(slices.Collect(withAllBelow(n)))), n.g.sequencer.OnceBuilt(ctx))
	}
}

func (n *automation) triesFirst(ctx context.Context) {
	if n.isReady() {
		return
	}
	enough, done := aMinuteAtMost(ctx)
	defer done()
	below := slices.Collect(withAllBelow(n))
	n.g.looksWhileItActs(enough, below, n.isReady, func() {
		var tryAgain []Mutation
		for _, of := range below {
			if of.tendedBy().anActuatorFailed() {
				tryAgain = append(tryAgain, &isNeededNow{of})
			}
		}
		if len(tryAgain) > 0 {
			if settled, err := n.g.applies(enough, tryAgain...); err == nil {
				_ = settled(enough)
			}
		}
	})
}

func lookedAt(things []thing) []sequencer.Event {
	return slices.Concat(aCheck.to(things...), theModels.to(things...), theUsage.to(things...))
}

func (g *graph) looksWhileItActs(ctx context.Context, at []thing, isSo func() bool, looked func()) {
	var actuators []Hook
	for _, n := range at {
		actuators = append(actuators, n.tendedBy().actuators...)
	}
	for {
		began := time.Now()
		_ = errors.Join(g.follows(ctx, lookedAt(at)), g.sequencer.OnceBuilt(ctx))
		looked()
		if isSo() {
			return
		}
		_ = g.onceDone(ctx, actuators...)
		if looked = func() {}; ctx.Err() != nil || !g.actedSince(began, at) {
			return
		}
	}
}

type isNeededNow struct{ of thing }

func (c *isNeededNow) apply(*graph) error { return c.of.tendedBy().neededSince.holds(time.Now()) }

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

package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type whatActs int

const (
	onlyLooks whatActs = iota
	waitsForWhatActs
	triesAgain
)

type wontStart struct{ because []problem.Problem }

func (w wontStart) Error() string { return w.Unwrap().Error() }

func (w wontStart) Unwrap() error { return w.because[len(w.because)-1].Err() }

func (n *automation) isReady() bool {
	return len(n.assess().keepsItFromRunning()) == 0 && n.knowsItsModel()
}

func (n *automation) canStart(ctx context.Context, then whatActs) error {
	if !n.isReady() {
		n.looksAgain(ctx, then)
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

func (n *automation) looksAgain(ctx context.Context, then whatActs) {
	below := slices.Collect(withAllBelow(n))
	follows := n.g.follows
	if then == onlyLooks {
		follows = n.g.followsForAMinute
	}
	if _ = errors.Join(follows(ctx, isAboutToBeUsed.to(below...)), n.g.sequencer.OnceBuilt(ctx)); then == onlyLooks {
		return
	}
	var actuators []Hook
	var tryAgain []Mutation
	for _, of := range below {
		actuators = append(actuators, of.tendedBy().actuators...)
		if then == triesAgain && of.tendedBy().anActuatorFailed() {
			tryAgain = append(tryAgain, &isNeededNow{of})
		}
	}
	if len(tryAgain) > 0 {
		_ = n.g.writer.applyAndFollow(ctx, tryAgain...)
	}
	_ = n.g.onceDone(ctx, actuators...)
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

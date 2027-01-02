package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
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

func (r *automationRun) canStart(ctx context.Context) (err error) {
	if r.byHand() {
		return r.n.canStart()
	}
	below := slices.Collect(withAllBelow(r.n))
	isKnown := func() bool {
		stillHears, unread := r.g.theApp().stillHears(), slices.ContainsFunc(below, isAnAppToBeRead)
		err = r.n.canStart()
		return !stillHears || err == nil && !unread
	}
	if isKnown() && err == nil {
		return nil
	}
	r.waits()
	enough, done := aMinuteAtMost(ctx)
	defer done()
	if _ = r.g.state.Until(enough, isKnown); err != nil {
		r.g.looksAgainWhileItActs(enough, time.Now(), r.n.isReady, below...)
		err = r.n.canStart()
	}
	return err
}

type notStarted struct {
	run     *automationRun
	because []problem.Problem
}

func (c *notStarted) apply(w state.Write, g *graph) error {
	c.run.shownNoMore()
	if c.run.occ.IsATime() {
		c.run.n.heldBack.Store(w, new(c.run.occ.At()))
	}
	var errs []error
	for _, p := range c.because {
		if p.Quiet || p.Failed != nil {
			continue
		}
		broken := whatsBroken(p)
		if key := broken.On.(statustree.Node).Key(); !g.notifyTool().told().Red(key) {
			told := reporters.RedNotice(key, broken.Reason(), time.Now())
			errs = append(errs, Notification{told}.apply(w, g))
			logf("notified: %s", told.Says())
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
	began := n.g.looksAt(enough, below...)
	var tryAgain []Mutation
	for _, of := range below {
		if of.tendedBy().anActuatorFailed() {
			tryAgain = append(tryAgain, &isNeededNow{of})
		}
	}
	if len(tryAgain) > 0 {
		_ = n.g.appliesAndSettles(enough, tryAgain...)
	}
	n.g.looksAgainWhileItActs(enough, began, n.isReady, below...)
}

func lookedAt(things []thing) []sequencer.Event {
	return slices.Concat(aCheck.to(things...), theModels.to(things...), theUsage.to(things...))
}

func (g *graph) looksAt(ctx context.Context, things ...thing) (began time.Time) {
	began = time.Now()
	_ = errors.Join(g.follows(ctx, lookedAt(things)), g.sequencer.OnceBuilt(ctx))
	return began
}

func (g *graph) looksAgainWhileItActs(ctx context.Context, began time.Time, isSo func() bool, at ...thing) {
	var actuators []Hook
	for _, n := range at {
		actuators = append(actuators, n.tendedBy().actuators...)
	}
	for !isSo() {
		if _ = g.onceDone(ctx, actuators...); ctx.Err() != nil || !actedSince(began, at) {
			return
		}
		began = g.looksAt(ctx, at...)
	}
}

type isNeededNow struct{ of thing }

func (c *isNeededNow) apply(w state.Write, _ *graph) error {
	return c.of.tendedBy().neededSince.Holds(w, time.Now())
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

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
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type wontStart struct{ because []problem.Problem }

func (w wontStart) Error() string { return w.Unwrap().Error() }

func (w wontStart) Unwrap() error { return w.because[len(w.because)-1].Err() }

func (n *automation) isReady() bool {
	return len(n.assess().keepsItFromRunning()) == 0 && n.knowsItsModel()
}

func (n *automation) holdsUp(r *automationRun) (why string) {
	def := n.runnable()
	if def == nil {
		return n.notRunnable().Error()
	}
	if err := n.mayRun(def, r.dryRun); err != nil {
		return err.Error()
	}
	if red := n.assess().keepsItFromRunning(); len(red) > 0 {
		return red[0].What.String()
	}
	if def.Prompt != nil {
		if _, err := n.runsOn(); err != nil {
			return err.Error()
		}
	}
	switch {
	case n.history().cantBeSaved():
		return "its run history can't be saved"
	case !r.byHand() && !n.knowsItsModel():
		return "whether its provider has its model isn't known yet"
	case !r.byHand() && n.g.theApp().stillHears() && anyOf(withAllBelow(n), isAnAppToBeRead):
		return "whether the apps it needs are running isn't known yet"
	}
	return ""
}

func (n *automation) canStart() error {
	if why := n.assess().keepsItFromRunning(); len(why) > 0 {
		return wontStart{why}
	}
	return nil
}

var errNotDue = errors.New("it's no longer to run")

type cantRunAnyMore struct{ error }

func (n *automation) letsGoOf(r *automationRun) error {
	if r.gap != nil {
		if _, is := n.stillToRun(*r.gap); !is {
			return errNotDue
		}
	}
	if !evaluating.Now(n.set).installed && !n.isToTakeAgain() || n.isGone() {
		return cantRunAnyMore{errors.New("not run: it was deleted while it waited for its turn")}
	}
	return nil
}

func (s *Stream) letsGoOfWhatWaitsOnIt() (each []*askedChange) {
	for n := range all[*automation](s.g) {
		if len(n.jobsFrom(s)) > 0 {
			each = append(each, askedOf(n, func(w looper.Write, n *automation) error { return n.letsGoOfWhatWaitsFor(w, s) }))
		}
	}
	return each
}

func (n *automation) letsGoOfWhatWaitsFor(w looper.Write, s *Stream) error {
	if hasFile(s) {
		return nil
	}
	for _, j := range n.jobsFrom(s) {
		n.g.queue.Removes(w, j.Name, cantRunAnyMore{errors.New("not run: the stream " + s.name + " was deleted while it waited for its turn")})
	}
	return nil
}

func (n *automation) jobsFrom(s *Stream) []itsJob {
	return slices.DeleteFunc(n.jobs(), func(j itsJob) bool {
		r := runIn(j)
		return r == nil || !r.isDue() || !j.HasntStarted() || !slices.ContainsFunc(j.Is.occ.Observed(), func(ev occurrence.Observed) bool { return ev.Stream == s.name })
	})
}

func (n *automation) holdsItsJobs(looper.Turn) (looper.Change[*automation], error) {
	isSettled := func(j itsJob) bool {
		r := runIn(j)
		if r == nil || !j.HasntStarted() {
			return true
		}
		return n.letsGoOf(r) == nil && (waitsForAnswer(j) || n.holdsUp(r) == j.Held)
	}
	if !slices.ContainsFunc(n.jobs(), func(j itsJob) bool { return !isSettled(j) }) {
		return nil, nil
	}
	return func(w looper.Write, n *automation) error {
		for _, j := range n.jobs() {
			if !isSettled(j) {
				n.settlesAJob(w, j)
			}
		}
		return nil
	}, nil
}

func (n *automation) settlesAJob(w looper.Write, j itsJob) (goes bool) {
	r := runIn(j)
	if why := n.letsGoOf(r); why != nil {
		n.g.queue.Removes(w, j.Name, why)
		return false
	}
	held := n.holdsUp(r)
	if held != j.Held {
		n.holdsOrGivesUp(w, j, held)
	}
	return held == ""
}

func waitsForAnswer(j itsJob) bool { return j.Held == "" && runIn(j).byHand() }

func (n *automation) holdsOrGivesUp(w looper.Write, j itsJob, why string) {
	if waitsForAnswer(j) && why != "" {
		n.g.queue.Removes(w, j.Name, givenUp{errors.New(why)})
		return
	}
	n.holds(w, j, why)
}

func (n *automation) holds(w looper.Write, j itsJob, why string) {
	if j.Is.line != nil {
		j.Is.line = waitingFor(why, *j.Is.line)
		n.g.queue.Says(w, j.Name, j.Is)
	}
	n.g.queue.Holds(w, j.Name, why)
}

func waitingFor(what string, line history.Entry) *history.Entry {
	if line.Reason = ""; what != "" {
		line.Reason = "waiting: " + what
	}
	return &line
}

type givenUp struct{ error }

func (is givenUp) Unwrap() error { return is.error }

type givesUp struct {
	of  *automation
	job string
	red []problem.Problem
}

func (c *givesUp) asks(*graph) ([]*askedChange, error) { return asksOf(c.of, nil, c.unlessItStarts) }

func (c *givesUp) unlessItStarts(w looper.Write, n *automation) error {
	j, is := n.jobNamed(c.job)
	if !is || !j.HasntStarted() || n.settlesAJob(w, j) {
		return nil
	}
	if c.red = n.assess().keepsItFromRunning(); len(c.red) == 0 {
		n.g.queue.Removes(w, j.Name, givenUp{errors.New(n.holdsUp(runIn(j)))})
		return nil
	}
	n.g.queue.Removes(w, j.Name, givenUp{wontStart{c.red}})
	return nil
}

type stopsARun []problem.Problem

func (because stopsARun) asks(g *graph) ([]*askedChange, error) {
	return asksOf(g.notifyTool(), nil, because.isTold)
}

func (because stopsARun) isTold(w looper.Write, n *notifyTool) error {
	var errs []error
	for _, p := range because {
		if p.Quiet || p.Failed != nil {
			continue
		}
		broken := whatsBroken(p)
		if key := broken.On.(statustree.Node).Key(); !n.told().Red(key) {
			told := reporters.RedNotice(key, broken.Reason(), time.Now())
			_, err := n.file(w, Notification{told}.notified().Notice)
			errs = append(errs, err)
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
		_ = errors.Join(n.g.followsForAMinute(ctx, lookedAt(slices.Collect(withAllBelow(n)))), n.g.OnceBuilt(ctx))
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
	var tryAgain isNeededNow
	for _, of := range below {
		if of.tendedBy().anActuatorFailed() {
			tryAgain = append(tryAgain, of)
		}
	}
	if len(tryAgain) > 0 {
		_ = n.g.does(enough, tryAgain)
	}
	n.g.looksAgainWhileItActs(enough, began, n.isReady, below...)
}

func lookedAt(things []thing) []looper.Event {
	return slices.Concat(aCheck.to(things...), theModels.to(things...), theUsage.to(things...))
}

func (g *graph) looksAt(ctx context.Context, things ...thing) (began time.Time) {
	began = time.Now()
	_ = errors.Join(g.follows(ctx, lookedAt(things)), g.OnceBuilt(ctx))
	return began
}

func (g *graph) looksAgainWhileItActs(ctx context.Context, began time.Time, isSo func() bool, at ...thing) {
	var actuators []*looper.Hook
	for _, n := range at {
		actuators = append(actuators, n.tendedBy().actuators()...)
	}
	for !isSo() {
		if _ = g.onceDone(ctx, actuators...); ctx.Err() != nil || !actedSince(began, at) {
			return
		}
		began = g.looksAt(ctx, at...)
	}
}

type isNeededNow []thing

func (all isNeededNow) asks(*graph) (each []*askedChange, err error) {
	for _, n := range all {
		each = append(each, askedOf(n, func(w looper.Write, n thing) error {
			n.tendedBy().IsNeededNow(w)
			return nil
		}))
	}
	return each, nil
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

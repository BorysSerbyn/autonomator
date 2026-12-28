package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

const LoopFactor = 3

const awakePoll = 15 * time.Second

type admission struct{ n *automation }

func cameByItself(j dispatch.Job) bool { return j.Why.Origin() == occurrence.OnEvent }

func (is admission) Takes(j dispatch.Job) bool {
	if !cameByItself(j) {
		return true
	}
	rd := is.n.assess()
	return rd.off() == "" && (rd.runs() || is.n.g.stillBuilds(is.n))
}

func (is admission) Admits(ctx context.Context, j dispatch.Job) (why occurrence.Actual, admitted bool) {
	if !cameByItself(j) {
		return j.Why, true
	}
	n, g, a, name := is.n, is.n.g, is.n.g.app, is.n.name
	rd := n.assess()
	if off := rd.off(); off != "" {
		logf("%s: dropped %s: %s", name, j.Why.ID(), off)
		g.passesOver(j.Why)
		if j.QueuedAt != nil {
			recordRun(a, j.Why, stoppedWaiting(j.QueuedAt, "not run: "+off+" while it waited for its turn"))
		}
		return j.Why, false
	}
	if n.ranAlready(j.Why) {
		return j.Why, false
	}
	if ctx.Err() != nil {
		logf("%s: %s %s", name, notStartedReason, j.Why.ForText())
		recordMissed(a, j.Why, droppedRun(j.QueuedAt, notStartedReason))
		return j.Why, false
	}
	if !untilFullyAwake(ctx, name) || !a.untilSettled(ctx, name) {
		err := errors.New("interrupted before it started (the daemon stopped while waiting for the computer to wake fully)")
		logf("%s: %v", name, err)
		run := runOutcome(j.Why.At(), time.Now(), err)
		run.QueuedAt = j.QueuedAt
		recordRun(a, j.Why, run)
		return j.Why, false
	}
	occ, fresh := n.fresh(rd.Config, j)
	if !fresh {
		return occ, false
	}
	c := &rated{Name: name, Occurrence: occ, QueuedAt: j.QueuedAt, Rate: rd.Config.Rate, At: time.Now()}
	if err := g.writer.apply(c); err != nil {
		logf("%s: not run %s: %v", name, j.Why.ForText(), err)
		g.passesOver(j.Why)
		return j.Why, false
	}
	if c.Why != "" {
		logf("%s: %s", name, c.Why)
	}
	return c.Occurrence, c.admitted
}

type rated struct {
	Name       string
	Occurrence occurrence.Actual
	QueuedAt   *time.Time
	Rate       int
	Waiting    bool
	At         time.Time
	admitted   bool
	Why        string
}

func (c *rated) apply(g *graph) error {
	n, err := g.automationNamed(c.Name)
	if err != nil {
		return err
	}
	occ := c.Occurrence
	attempts, started := n.counted(c.At)
	switch {
	case c.Rate > 0 && attempts+1 > LoopFactor*c.Rate:
		why := said.F("it was due to run %d times in the last hour, more than %d times its rate (%d an hour)", attempts+1, LoopFactor, c.Rate)
		if !c.Waiting {
			why = said.T(why, "; its action may be setting it off again (a loop)")
		}
		reason := said.T("paused: ", why, ". Resume it with `", said.Cmd(Hooks.Name(), "resume", c.Name), "`")
		n.paused.Store(&pause{PastRate: &why})
		c.Why = reason.String()
		g.file(n, occ, history.Entry{Run: runstatus.Run{StartedAt: c.At, FinishedAt: &c.At, QueuedAt: c.QueuedAt, Outcome: runstatus.OutcomeSkipped, Reason: reason.String()}})
		return nil
	case c.Waiting:
		c.Why = fmt.Sprintf("dropped %s: %d runs of it are waiting already", occ.ID(), dispatch.MaxPending)
		g.file(n, occ, history.Entry{Run: droppedRun(c.QueuedAt, fmt.Sprintf("not run: %d runs of it were waiting already", dispatch.MaxPending)), Counted: true})
		return nil
	case c.Rate > 0 && started >= c.Rate:
		c.Why = fmt.Sprintf("dropped %s: it already ran %d times in the last hour (its rate)", occ.ID(), c.Rate)
		g.file(n, occ, history.Entry{Run: droppedRun(c.QueuedAt, fmt.Sprintf("not run: it already ran %d times in the last hour (its rate)", c.Rate)), Counted: true})
		return nil
	}
	c.admitted = g.file(n, occ, history.Entry{Run: runstatus.Run{StartedAt: c.At, QueuedAt: c.QueuedAt, Outcome: runstatus.OutcomeRunning}, Counted: true}).ID != ""
	return nil
}

func (n *automation) ranAlready(occ occurrence.Actual) bool {
	_, ran := n.automator.runs.Newest(func(e history.Entry) bool { return e.FinishedAt != nil && e.Occurrence == occ.Key() })
	return ran && occ.IsATime()
}

func (n *automation) fresh(c RunConfig, j dispatch.Job) (occurrence.Actual, bool) {
	occ := j.Why
	if late, stale := occ.Stale(time.Now(), c.Staleness); stale {
		log, reason := occ.MissedText(late)
		logf("%s: %s", n.name, log)
		recordMissed(n.g.app, occ, droppedRun(j.QueuedAt, reason))
		return occ, false
	}
	if len(occ.Observed()) == 0 {
		return occ, true
	}
	fresh, stale := occ.Split(time.Now(), c.Staleness)
	if !stale.Empty() {
		recordMissed(n.g.app, stale, droppedRun(nil, "not run: it went stale waiting for its turn"))
	}
	return fresh, true
}

func (n *automation) counted(now time.Time) (attempts, started int) {
	for _, e := range n.automator.runs.Kept() {
		if e.Counted && now.Sub(e.StartedAt) < rateWindow {
			attempts++
			if e.Outcome.Started() {
				started++
			}
		}
	}
	return attempts, started
}

func (g *graph) file(n *automation, occ occurrence.Actual, e history.Entry) history.Entry {
	e.Run, e.Events = forOccurrence(e.Run, occ), occ.Observed()
	filed, err := n.file(e)
	if filed.FinishedAt != nil {
		err = errors.Join(err, n.gapRan(filed.Run))
	}
	n.filed(err)
	return filed
}

func (is admission) Full(j dispatch.Job) {
	n := is.n
	if ask := askedBy(j); ask != nil {
		ask.answer(nil, fmt.Errorf("not run: %d runs of %s are waiting already", dispatch.MaxPending, n.name))
		return
	}
	rd := n.assess()
	if rd.off() != "" {
		n.g.passesOver(j.Why)
		return
	}
	c := &rated{Name: n.name, Occurrence: j.Why, Rate: rd.Config.Rate, Waiting: true, At: time.Now()}
	if err := n.g.writer.apply(c); err != nil {
		logf("%s: %v", n.name, err)
	}
	logf("%s: %s", n.name, c.Why)
}

func (is admission) Outnumbered(j dispatch.Job) { is.n.g.passesOver(j.Why) }

func (is admission) Late(j dispatch.Job) {
	late, _ := j.Why.Stale(j.At, 0)
	log, reason := j.Why.MissedText(late)
	logf("%s: %s", is.n.name, log)
	if _, alone := is.n.standsAlone(); alone || j.TakenOn || j.Why.IsATime() {
		recordMissed(is.n.g.app, j.Why, runstatus.Run{StartedAt: j.Why.At(), Outcome: runstatus.OutcomeMissed, Reason: reason})
	}
}

func (is admission) Queued(j dispatch.Job) {
	ask := askedBy(j)
	if is.n.ranAlready(j.Why) {
		return
	}
	logf("%s: queued behind another run %s", is.n.name, j.Why.ForText())
	ask.begin()
	if !ask.shows(j.Why) {
		return
	}
	if err := is.n.g.writer.apply(&queued{is.n, j}); err != nil {
		logf("%s: couldn't show that it's queued: %v", is.n.name, err)
	}
}

type queued struct {
	of *automation
	j  dispatch.Job
}

func (c *queued) apply(g *graph) error {
	if !g.disp.StillQueued(c.j) {
		return nil
	}
	run := runstatus.Run{StartedAt: *c.j.QueuedAt, QueuedAt: c.j.QueuedAt, Outcome: runstatus.OutcomeQueued}
	g.file(c.of, c.j.Why, history.Entry{Run: run})
	return nil
}

func untilFullyAwake(ctx context.Context, name string) bool {
	if sysenv.FullyAwake() {
		return true
	}
	logf("%s: waiting for the computer to wake fully (it's in a maintenance wake)", name)
	for !sysenv.FullyAwake() {
		if !sysenv.Wait(ctx, awakePoll) {
			return false
		}
	}
	return sysenv.Wait(ctx, WakeSettle)
}

func droppedRun(queuedAt *time.Time, reason string) runstatus.Run {
	now := time.Now()
	return runstatus.Run{StartedAt: now, FinishedAt: &now, QueuedAt: queuedAt, Outcome: runstatus.OutcomeMissed, Reason: reason}
}

func stoppedWaiting(queuedAt *time.Time, reason string) runstatus.Run {
	now := time.Now()
	return runstatus.Run{StartedAt: now, FinishedAt: &now, QueuedAt: queuedAt, Outcome: runstatus.OutcomeStopped, Reason: reason}
}

func recordMissed(a *App, occ occurrence.Actual, run runstatus.Run) {
	n := a.graph.automation(occ.Hook())
	if n == nil {
		a.graph.passesOver(occ)
		return
	}
	since, err := n.automator.runs.From(occ.At())
	if err != nil || slices.ContainsFunc(since, func(e history.Entry) bool { return e.Outcome != runstatus.OutcomeQueued && e.Occurrence == occ.Key() }) {
		a.graph.passesOver(occ)
		return
	}
	recordRun(a, occ, run)
}

func (n *automation) way(why occurrence.Actual) dispatch.Way {
	def := n.runnable()
	if def == nil {
		return dispatch.Way{}
	}
	c := def.Config
	if why.Origin() != occurrence.OnEvent {
		return dispatch.Way{OneAtATime: c.Queued}
	}
	return dispatch.Way{OneAtATime: c.Queued, Merges: c.Batch, Keeps: occurrence.MaxBatch, StaleAfter: c.Staleness}
}

type passedOver struct{ occ occurrence.Actual }

func (c *passedOver) apply(g *graph) error {
	e := entryFor(c.occ, runstatus.Run{})
	unsettled := g.noLongerWait(e)
	n := g.automation(e.Hook)
	if n == nil {
		return unsettled
	}
	n.filed(errors.Join(n.noted(e), unsettled))
	return nil
}

func (g *graph) passesOver(occ occurrence.Actual) {
	if err := g.writer.apply(&passedOver{occ}); err != nil {
		logf("%s: couldn't note that it passed over %s: %v", occ.Hook(), occ.ID(), err)
	}
}

func errNotInstalled(name string) error { return fmt.Errorf("%s isn't installed", name) }

func (g *graph) notThere(j dispatch.Job) {
	if g.automation(j.Hook()) == nil && !j.Why.CatchesUp() && !j.Why.Empty() {
		logf("%s: not run %s: it's no longer installed", j.Hook(), j.Why.ForText())
		_ = notRun(g.app, j, errNotInstalled(j.Hook()))
	}
}

func (g *graph) drop(name, why string) int {
	dropped := g.disp.Drop(name)
	for _, j := range dropped {
		_ = notRun(g.app, j, errors.New(why))
	}
	return len(dropped)
}

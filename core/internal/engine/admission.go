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

func (n *automation) takes(j dispatch.Job, heardAt time.Time) bool {
	rd := n.assess()
	if rd.off() != "" || !rd.runs() && !n.g.stillBuilds(n) {
		return false
	}
	if late, stale := j.Why.Stale(heardAt, rd.Config.Staleness); stale && !rd.Config.StandsAlone && !j.Why.IsATime() {
		log, _ := j.Why.MissedText(late)
		logf("%s: %s", n.name, log)
		return false
	}
	return true
}

func (is admission) Admits(ctx context.Context, j dispatch.Job) (why occurrence.Actual, admitted bool) {
	if !cameByItself(j) {
		return j.Why, true
	}
	n, g, a, name := is.n, is.n.g, is.n.g.app, is.n.name
	rd := n.assess()
	if off := rd.off(); off != "" {
		logf("%s: dropped %s: %s", name, j.Why.ID(), off)
		if j.QueuedAt != nil {
			recordTurn(a, j, stoppedWaiting(j.QueuedAt, "not run: "+off+" while it waited for its turn"))
		} else {
			g.passesOver(j)
		}
		return j.Why, false
	}
	if n.ranAlready(j.Why) {
		return j.Why, false
	}
	if ctx.Err() != nil || !untilFullyAwake(ctx, name) || !a.untilSettled(ctx, name) {
		if daemonStops(ctx) {
			logf("%s: the daemon stops before its turn: it waits for the next start %s", name, j.Why.ForText())
			n.waitsThroughAStop(j)
		} else {
			recordTurn(a, j, stoppedWaiting(j.QueuedAt, stoppedWhileWaiting))
		}
		return j.Why, false
	}
	if late, stale := j.Why.Stale(time.Now(), rd.Config.Staleness); stale && j.Why.IsATime() {
		log, reason := j.Why.MissedText(late)
		logf("%s: %s", name, log)
		recordMissed(a, j, droppedRun(j.QueuedAt, reason))
		return j.Why, false
	}
	c := &rated{Job: j, Rate: rd.Config.Rate, Staleness: rd.Config.Staleness, At: time.Now()}
	if err := g.writer.apply(c); err != nil {
		logf("%s: not run %s: %v", name, j.Why.ForText(), err)
		g.passesOver(j)
		return j.Why, false
	}
	if c.Why != "" {
		logf("%s: %s", name, c.Why)
	}
	return c.occ, c.admitted
}

func (n *automation) waitsThroughAStop(j dispatch.Job) {
	if j.Why.IsATime() && n.automator.open(runstatus.Run{OccurrenceID: j.Why.ID()}).ID == "" {
		inLine := entryFor(j.Why, runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeQueued})
		if err := n.g.writer.apply(&ranRun{Name: n.name, Entry: inLine}); err != nil {
			logf("%s: couldn't note that it waits for the next start: %v", n.name, err)
		}
	}
}

type rated struct {
	Job       dispatch.Job
	Rate      int
	Staleness time.Duration
	Full      bool
	At        time.Time
	occ       occurrence.Actual
	admitted  bool
	Why       string
}

func (c *rated) apply(g *graph) error {
	n, err := g.automationNamed(c.Job.Hook())
	if err != nil {
		return err
	}
	c.occ = n.waitsFor(c.Job)
	if late, stale := c.occ.Stale(c.At, c.Staleness); stale && !c.Full && !c.occ.IsATime() {
		var reason string
		c.Why, reason = c.occ.MissedText(late)
		g.file(n, c.occ, history.Entry{Run: droppedRun(c.Job.QueuedAt, reason)})
		return nil
	}
	if fresh, stale := c.occ.Split(c.At, c.Staleness); !c.Full && !stale.Empty() && !c.occ.IsATime() {
		g.file(n, stale, history.Entry{Run: droppedRun(nil, "not run: it went stale waiting for its turn")})
		n.filed(n.keepsWaitingFor(c.Job, fresh.Observed()))
		c.occ = fresh
	}
	occ := c.occ
	attempts, started := n.counted(c.At)
	switch {
	case c.Rate > 0 && attempts+1 > LoopFactor*c.Rate:
		why := said.F("it was due to run %d times in the last hour, more than %d times its rate (%d an hour)", attempts+1, LoopFactor, c.Rate)
		if !c.Full {
			why = said.T(why, "; its action may be setting it off again (a loop)")
		}
		reason := said.T("paused: ", why, ". Resume it with `", said.Cmd(Hooks.Name(), "resume", n.name), "`")
		n.paused.Store(&pause{PastRate: &why})
		c.Why = reason.String()
		g.file(n, occ, history.Entry{Run: runstatus.Run{StartedAt: c.At, FinishedAt: &c.At, QueuedAt: c.Job.QueuedAt, Outcome: runstatus.OutcomeSkipped, Reason: reason.String()}})
		return nil
	case c.Full:
		c.Why = fmt.Sprintf("dropped %s: %d runs of it are waiting already", occ.ID(), dispatch.MaxPending)
		g.file(n, occ, history.Entry{Run: droppedRun(c.Job.QueuedAt, fmt.Sprintf("not run: %d runs of it were waiting already", dispatch.MaxPending)), Counted: true})
		return nil
	case c.Rate > 0 && started >= c.Rate:
		c.Why = fmt.Sprintf("dropped %s: it already ran %d times in the last hour (its rate)", occ.ID(), c.Rate)
		g.file(n, occ, history.Entry{Run: droppedRun(c.Job.QueuedAt, fmt.Sprintf("not run: it already ran %d times in the last hour (its rate)", c.Rate)), Counted: true})
		return nil
	}
	c.admitted = g.file(n, occ, history.Entry{Run: runstatus.Run{StartedAt: c.At, QueuedAt: c.Job.QueuedAt, Outcome: runstatus.OutcomeRunning}, Counted: true}).ID != ""
	return nil
}

func (n *automation) ranAlready(occ occurrence.Actual) bool {
	_, ran := n.automator.runs.Newest(func(e history.Entry) bool { return e.FinishedAt != nil && e.Occurrence == occ.Key() })
	return ran && occ.IsATime()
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
		n.g.passesOver(j)
		return
	}
	c := &rated{Job: j, Rate: rd.Config.Rate, Full: true, At: time.Now()}
	if err := n.g.writer.apply(c); err != nil {
		logf("%s: %v", n.name, err)
	}
	logf("%s: %s", n.name, c.Why)
}

func (is admission) Repeated(j dispatch.Job) {
	if j.Kept != "" {
		is.n.g.passesOver(j)
	}
}

func (is admission) Late(j dispatch.Job) {
	late, _ := j.Why.Stale(j.At, 0)
	log, reason := j.Why.MissedText(late)
	logf("%s: %s", is.n.name, log)
	recordMissed(is.n.g.app, j, runstatus.Run{StartedAt: j.Why.At(), Outcome: runstatus.OutcomeMissed, Reason: reason})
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
	g.file(c.of, c.of.waitsFor(c.j), history.Entry{Run: run})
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

func recordMissed(a *App, j dispatch.Job, run runstatus.Run) {
	n, occ := a.graph.automation(j.Hook()), j.Why
	if n == nil {
		return
	}
	since, err := n.automator.runs.From(occ.At())
	if err != nil || slices.ContainsFunc(since, func(e history.Entry) bool { return e.Outcome != runstatus.OutcomeQueued && e.Occurrence == occ.Key() }) {
		a.graph.passesOver(j)
		return
	}
	recordTurn(a, j, run)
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
	return dispatch.Way{OneAtATime: c.Queued, StaleAfter: c.Staleness}
}

type passedOver struct{ j dispatch.Job }

func (c *passedOver) apply(g *graph) error {
	n := g.automation(c.j.Hook())
	if n == nil {
		return errNotInstalled(c.j.Hook())
	}
	n.filed(errors.Join(n.noted(entryFor(n.waitsFor(c.j), runstatus.Run{})), n.keepsWaitingFor(c.j, nil)))
	return nil
}

func (g *graph) passesOver(j dispatch.Job) {
	if err := g.writer.apply(&passedOver{j}); err != nil {
		logf("%s: couldn't note that it passed over %s: %v", j.Hook(), j.Why.ID(), err)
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

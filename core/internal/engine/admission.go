package engine

import (
	"context"
	"errors"
	"fmt"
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
	n, name := is.n, is.n.name
	rd := n.assess()
	turn := &turnTaken{Job: j, At: time.Now(), Config: rd.Config}
	switch off := rd.off(); {
	case off != "":
		turn.Not = wentOff(j, off)
	case ctx.Err() == nil && untilFullyAwake(ctx, name) && n.g.app.untilSettled(ctx, name):
		turn.At = time.Now()
	case daemonStops(ctx):
		logf("%s: the daemon stops before its turn: it waits for the next start %s", name, j.Why.ForText())
		return j.Why, false
	default:
		turn.Not = new(stoppedWaiting(j.QueuedAt, stoppedWhileWaiting))
	}
	return turn.taken(n)
}

type turnTaken struct {
	Job      dispatch.Job
	Config   RunConfig
	Not      *runstatus.Run
	Full     bool
	At       time.Time
	occ      occurrence.Actual
	admitted bool
	why      string
}

func (c *turnTaken) taken(n *automation) (occ occurrence.Actual, admitted bool) {
	if err := n.g.writer.apply(c); err != nil {
		c.why = "not run " + c.Job.Why.ForText() + ": " + err.Error()
	}
	if c.why != "" {
		logf("%s: %s", n.name, c.why)
	}
	return c.occ, c.admitted
}

func (c *turnTaken) apply(g *graph) error {
	n, err := g.automationNamed(c.Job.Hook())
	if err != nil {
		return err
	}
	if c.Not == nil && n.history().cantBeSaved() {
		c.why = "waits until its run history can be saved: " + c.Job.Why.ForText()
		n.forgetsItWaits(c.Job)
		return nil
	}
	r, due, unread := n.itsDue(c.Job)
	if !due {
		n.forgetsItWaits(c.Job)
		return nil
	}
	c.occ = r.For(n.name)
	turnedAway := func(occ occurrence.Actual, why string, run runstatus.Run, counted bool) {
		c.why = why
		n.puts(occ, history.Entry{Run: run, Counted: counted})
	}
	if unread != nil {
		reason := "not run: it may have run already, as the run history since then can't be read"
		turnedAway(c.occ, reason+": "+unread.Error(), droppedRun(c.Job.QueuedAt, reason), false)
		return nil
	}
	if c.Not != nil {
		turnedAway(c.occ, c.occ.ID()+": "+c.Not.Reason, *c.Not, false)
		return nil
	}
	if late, stale := c.occ.Stale(c.At, c.Config.Staleness); stale && !c.Full {
		log, reason := c.occ.MissedText(late)
		turnedAway(c.occ, log, droppedRun(c.Job.QueuedAt, reason), false)
		return nil
	}
	if fresh, stale := c.occ.Split(c.At, c.Config.Staleness); !c.Full && !stale.Empty() && !c.occ.IsATime() {
		turnedAway(stale, "", droppedRun(nil, "not run: it went stale waiting for its turn"), false)
		c.occ = fresh
	}
	rate := c.Config.Rate
	attempts, started := n.counted(c.At)
	switch {
	case rate > 0 && attempts+1 > LoopFactor*rate:
		why := said.F("it was due to run %d times in the last hour, more than %d times its rate (%d an hour)", attempts+1, LoopFactor, rate)
		if !c.Full {
			why = said.T(why, "; its action may be setting it off again (a loop)")
		}
		reason := said.T("paused: ", why, ". Resume it with `", said.Cmd(Hooks.Name(), "resume", n.name), "`").String()
		n.paused.Store(&pause{PastRate: &why})
		turnedAway(c.occ, reason, runstatus.Run{StartedAt: c.At, FinishedAt: &c.At, QueuedAt: c.Job.QueuedAt, Outcome: runstatus.OutcomeSkipped, Reason: reason}, false)
	case c.Full:
		waiting := fmt.Sprintf("%d runs of it were waiting already", dispatch.MaxPending)
		turnedAway(c.occ, "dropped "+c.occ.ID()+": "+waiting, droppedRun(c.Job.QueuedAt, "not run: "+waiting), true)
	case rate > 0 && started >= rate:
		already := fmt.Sprintf("it already ran %d times in the last hour (its rate)", rate)
		turnedAway(c.occ, "dropped "+c.occ.ID()+": "+already, droppedRun(c.Job.QueuedAt, "not run: "+already), true)
	default:
		n.puts(c.occ, history.Entry{Run: runstatus.Run{StartedAt: c.At, QueuedAt: c.Job.QueuedAt, Outcome: runstatus.OutcomeRunning}, Counted: true})
		c.admitted = true
	}
	return nil
}

func (n *automation) turnsAway(j dispatch.Job, run runstatus.Run) {
	(&turnTaken{Job: j, Not: &run}).taken(n)
}

func (n *automation) turnsAwayWhatWaits(why string) (turnedAway int) {
	for _, r := range n.waits.Runs() {
		if left, due, _ := n.stillDue(r); due {
			n.turnsAway(jobAsked(askingForWhatWaits(n.name, left)), stoppedWaiting(&r.Since, why))
			turnedAway++
		}
	}
	return turnedAway
}

func (n *automation) puts(occ occurrence.Actual, e history.Entry) {
	e.Run, e.Events = forOccurrence(e.Run, occ), occ.Observed()
	n.filed(n.noted(e))
	n.notes(e, nil)
}

func (n *automation) counted(now time.Time) (attempts, started int) {
	count := func(e *history.Entry) {
		if e.Counted && now.Sub(e.StartedAt) < rateWindow {
			attempts++
			if e.Outcome.Started() {
				started++
			}
		}
	}
	for _, r := range n.itsUnwritten() {
		count(&r.Entry)
	}
	n.history().runs.EachKept(func(e *history.Entry) {
		if !n.hasUnwritten(func(r *unwrittenRun) bool { return r.ID == e.ID }) {
			count(e)
		}
	})
	return attempts, started
}

func (is admission) Full(j dispatch.Job) {
	n := is.n
	if ask := askedBy(j); ask != nil {
		ask.answer(nil, fmt.Errorf("not run: %d runs of %s are waiting already", dispatch.MaxPending, n.name))
		return
	}
	rd := n.assess()
	turn := &turnTaken{Job: j, Full: true, At: time.Now(), Config: rd.Config}
	if off := rd.off(); off != "" {
		turn.Not = wentOff(j, off)
	}
	turn.taken(n)
}

func wentOff(j dispatch.Job, off string) *runstatus.Run {
	return new(stoppedWaiting(j.QueuedAt, "not run: "+off+" while it waited for its turn"))
}

func (is admission) Replaced(j dispatch.Job) {
	if err := is.n.g.writer.apply(&replacedByLater{j}); err != nil {
		logf("%s: couldn't note that a later time replaced %s: %v", is.n.name, j.Why.ID(), err)
	}
}

func (is admission) Late(j dispatch.Job) {
	late, _ := j.Why.Stale(j.At, 0)
	_, reason := j.Why.MissedText(late)
	is.n.turnsAway(j, runstatus.Run{StartedAt: j.Why.At(), Outcome: runstatus.OutcomeMissed, Reason: reason})
}

func (is admission) Queued(j dispatch.Job) {
	ask := askedBy(j)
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
	why := c.j.Why
	if cameByItself(c.j) {
		r, due, _ := c.of.itsDue(c.j)
		if !due {
			return nil
		}
		why = r.For(c.of.name)
	}
	c.of.notes(entryFor(why, runstatus.Run{StartedAt: *c.j.QueuedAt, QueuedAt: c.j.QueuedAt, Outcome: runstatus.OutcomeQueued}), nil)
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

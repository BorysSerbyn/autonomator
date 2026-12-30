package engine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/mainloop"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/todo"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

const LoopFactor = 3

const awakePoll = 15 * time.Second

type admission struct{ n *automation }

func (is admission) Admits(ctx context.Context, j dispatch.Job) (why occurrence.Actual, admitted bool) {
	n := is.n
	_ = n.g.loop.OnceBuilt(ctx)
	if n.g.automation(n.name) == nil {
		n.g.notThere(j)
		return j.Why, false
	}
	if j.Why.Origin() == occurrence.Manual {
		return j.Why, true
	}
	if ctx.Err() != nil || !untilFullyAwake(ctx, n.name) || !n.g.app.untilSettled(ctx, n.name) {
		if daemonStops(ctx) {
			logf("%s: the daemon stops before its turn: what it has to run waits for the next start", n.name)
		}
		return j.Why, false
	}
	turn := &turnTaken{of: n, j: j}
	if err := n.g.writer.apply(turn); err != nil {
		logf("%s: not run %s: %v", n.name, j.Why.ForText(), err)
	}
	return turn.occ, turn.admitted
}

type turnTaken struct {
	of       *automation
	j        dispatch.Job
	occ      occurrence.Actual
	admitted bool
}

func (c *turnTaken) apply(*graph) error {
	n := c.of
	if n.history().cantBeSaved() {
		logf("%s: waits until its run history can be saved: %s", n.name, c.j.Why.ForText())
		n.forgetsItWaits(c.j)
		return nil
	}
	next, unread := n.toDo().next(n)
	if next.IsOver() || next.CatchesUp() && n.runnable() == nil {
		n.forgetsItWaits(c.j)
		return nil
	}
	c.occ, c.admitted = n.letsRun(next, unread, c.j.QueuedAt)
	return nil
}

func (n *automation) letsRun(i todo.Item, unread error, queuedAt *time.Time) (occ occurrence.Actual, runs bool) {
	occ = i.For(n.name)
	now, rd := time.Now(), n.assess()
	late, stale := occ.Stale(now, rd.Config.Staleness)
	switch {
	case unread != nil:
		reason := "not run: it may have run already, as the run history since then can't be read"
		logf("%s: %s: %v", n.name, reason, unread)
		n.turnsAway(occ, droppedRun(queuedAt, reason))
		return occ, false
	case i.CatchesUp():
		n.puts(occ, history.Entry{Run: runstatus.Run{StartedAt: now, Outcome: runstatus.OutcomeRunning}})
		return occ, true
	case rd.off() != "":
		n.turnsAway(occ, stoppedWaiting(queuedAt, "not run: "+rd.off()+" while it waited for its turn"))
		return occ, false
	case stale:
		n.missesIt(occ, late, queuedAt)
		return occ, false
	}
	if fresh, old := occ.Split(now, rd.Config.Staleness); !old.Empty() && !occ.IsATime() {
		n.turnsAway(old, droppedRun(nil, "not run: it went stale waiting for its turn"))
		occ = fresh
	}
	attempts, started := n.counted(now)
	rate := rd.Config.Rate
	switch {
	case n.isFarPast(rate, attempts):
		n.pausesFor(occ, rate, attempts, queuedAt, "; its action may be setting it off again (a loop)")
	case rate > 0 && started >= rate:
		n.turnsAwayCounted(occ, queuedAt, fmt.Sprintf("it already ran %d times in the last hour (its rate)", rate))
	default:
		n.puts(occ, history.Entry{Run: runstatus.Run{StartedAt: now, QueuedAt: queuedAt, Outcome: runstatus.OutcomeRunning}, Counted: true})
		return occ, true
	}
	return occ, false
}

func (n *automation) isFarPast(rate, attempts int) bool {
	return rate > 0 && attempts+1 > LoopFactor*rate
}

func (n *automation) pausesFor(occ occurrence.Actual, rate, attempts int, queuedAt *time.Time, perhaps string) {
	why := said.T(said.F("it was due to run %d times in the last hour, more than %d times its rate (%d an hour)", attempts+1, LoopFactor, rate), perhaps)
	reason := said.T("paused: ", why, ". Resume it with `", said.Cmd(Hooks.Name(), "resume", n.name), "`").String()
	n.paused.Store(&pause{PastRate: &why})
	run := droppedRun(queuedAt, reason)
	run.Outcome = runstatus.OutcomeSkipped
	n.turnsAway(occ, run)
}

const MaxWaiting = 50

func (n *automation) turnsAwayWhatCantWait(context.Context, *App, tryAgain) (ownChange[*automation], error) {
	if late, tooMany := n.whatCantWait(time.Now()); len(late)+len(tooMany) == 0 {
		return nil, nil
	}
	return func(n *automation) error {
		now := time.Now()
		late, tooMany := n.whatCantWait(now)
		for _, occ := range late {
			ago, _ := occ.Stale(now, 0)
			n.missesIt(occ, ago, nil)
		}
		for _, occ := range tooMany {
			rate := n.runnable().Config.Rate
			if attempts, _ := n.counted(now); n.isFarPast(rate, attempts) {
				n.pausesFor(occ, rate, attempts, nil, "")
				return nil
			}
			n.turnsAwayCounted(occ, nil, fmt.Sprintf("%d runs of it were waiting already", MaxWaiting))
		}
		return nil
	}, nil
}

func (n *automation) whatCantWait(now time.Time) (late, tooMany []occurrence.Actual) {
	def, waiting := n.runnable(), n.toDo().items.Waiting()
	if def == nil || len(waiting) == 0 || n.history().cantBeSaved() {
		return nil, nil
	}
	room := MaxWaiting
	if !n.hasUnwritten(func(r *unwrittenRun) bool { return (r.Counted || r.Began()) && !r.Ended() }) {
		room++
	}
	for _, i := range waiting {
		_, stale := i.For(n.name).Stale(now, def.Config.Staleness)
		if !stale && len(waiting) <= MaxWaiting {
			continue
		}
		left, unread := n.leftOf(i)
		switch {
		case left.IsOver() || unread != nil || n.hasItsTurn(i):
		case stale:
			late = append(late, left.For(n.name))
		case room == 0:
			tooMany = append(tooMany, left.For(n.name))
		default:
			room--
		}
	}
	if len(late)+len(tooMany) > 0 && n.assess().off() != "" {
		return nil, nil
	}
	return late, tooMany
}

func (n *automation) missesIt(occ occurrence.Actual, late time.Duration, queuedAt *time.Time) {
	log, reason := occ.MissedText(late)
	logf("%s: %s", n.name, log)
	run := droppedRun(queuedAt, reason)
	if queuedAt == nil {
		run.StartedAt = occ.At()
	}
	n.puts(occ, history.Entry{Run: run})
}

func (n *automation) turnsAway(occ occurrence.Actual, run runstatus.Run) {
	logf("%s: %s: %s", n.name, occ.ID(), run.Reason)
	n.puts(occ, history.Entry{Run: run})
}

func (n *automation) turnsAwayCounted(occ occurrence.Actual, queuedAt *time.Time, why string) {
	logf("%s: dropped %s: %s", n.name, occ.ID(), why)
	n.puts(occ, history.Entry{Run: droppedRun(queuedAt, "not run: "+why), Counted: true})
}

func (n *automation) turnsAwayWhatWaits(why string) (some bool, err error) {
	err = n.g.writer.apply(&changeOf[*automation]{n, func(n *automation) error {
		for _, i := range n.toDo().items.Waiting() {
			if left, _ := n.leftOf(i); !left.IsOver() {
				n.turnsAway(left.For(n.name), stoppedWaiting(&i.Since, why))
				some = true
			}
		}
		return nil
	}})
	return some, err
}

func (n *automation) puts(occ occurrence.Actual, e history.Entry) {
	e.Run, e.Events = forOccurrence(e.Run, occ), occ.Observed()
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
	askedBy(j).answer(nil, fmt.Errorf("not run: %d runs of %s are waiting already", dispatch.MaxPending, is.n.name))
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
	if why.Origin() != occurrence.Manual {
		next, _ := c.of.toDo().next(c.of)
		if next.IsOver() || next.CatchesUp() {
			return nil
		}
		why = next.For(c.of.name)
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

func (n *automation) jobFor(why occurrence.Actual, ask any) *dispatch.Job {
	return dispatch.Job{Why: why, Ask: ask, Way: n.way(why), Admits: admission{n}}.InTurn(func(ctx context.Context, j dispatch.Job) error {
		return n.carriesOut(mainloop.OnItsOwn(ctx), j)
	})
}

func (n *automation) way(why occurrence.Actual) dispatch.Way {
	w := dispatch.Way{OnlyLatest: why.Origin() != occurrence.Manual}
	if def := n.runnable(); def != nil {
		w.OneAtATime = def.Config.Queued
		if why.Origin() == occurrence.OnEvent {
			w.StaleAfter = def.Config.Staleness
		}
	}
	return w
}

func (g *graph) notThere(j dispatch.Job) {
	if !j.Why.CatchesUp() && !j.Why.Empty() {
		logf("%s: not run %s: it's no longer installed", j.Of(), j.Why.ForText())
		_ = notRun(g.app, j, errNotInstalled(j.Of()))
	}
}

func (g *graph) drop(name, why string) int {
	dropped := g.disp.Drop(name)
	for _, j := range dropped {
		_ = notRun(g.app, j, errors.New(why))
	}
	return len(dropped)
}

package engine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/todo"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

const LoopFactor = 3

const awakePoll = 15 * time.Second

func (n *automation) wouldRun(i todo.Item, unread error) bool {
	return !n.history().cantBeSaved() && !i.IsOver() && (!i.CatchesUp() || n.runnable() != nil) && n.whyNot(i, unread, nil) == nil
}

func (n *automation) whyNot(i todo.Item, unread error, queuedAt *time.Time) (turnsAway ownChange[*automation]) {
	occ, now, rd := i.For(n.name), time.Now(), n.assess()
	late, stale := occ.Stale(now, rd.Config.Staleness)
	switch {
	case unread != nil:
		reason := "not run: it may have run already, as the run history since then can't be read"
		return func(n *automation) error {
			logf("%s: %s: %v", n.name, reason, unread)
			return n.turnsAway(occ, droppedRun(queuedAt, reason))
		}
	case i.CatchesUp():
		return nil
	case rd.off() != "":
		return func(n *automation) error {
			return n.turnsAway(occ, stoppedWaiting(queuedAt, "not run: "+rd.off()+" while it waited for its turn"))
		}
	case stale:
		return func(n *automation) error { return n.missesIt(occ, late, queuedAt) }
	}
	attempts, started := n.counted(now)
	rate, over := rd.Config.Rate, n.overLimit()
	switch {
	case n.isFarPast(rate, attempts):
		return func(n *automation) error {
			return n.pausesFor(occ, rate, attempts, queuedAt, "; its action may be setting it off again (a loop)")
		}
	case rate > 0 && started >= rate:
		return func(n *automation) error {
			return n.turnsAwayCounted(occ, queuedAt, fmt.Sprintf("it already ran %d times in the last hour (its rate)", rate))
		}
	case rd.Config.UsesModel && over != "":
		skipped := droppedRun(queuedAt, over)
		skipped.Outcome = runstatus.OutcomeSkipped
		return func(n *automation) error {
			logf("%s: skipped: %s", n.name, over)
			return n.puts(occ, history.Entry{Run: skipped, Counted: true})
		}
	}
	return nil
}

func (n *automation) isFarPast(rate, attempts int) bool {
	return rate > 0 && attempts+1 > LoopFactor*rate
}

func (n *automation) pausesFor(occ occurrence.Actual, rate, attempts int, queuedAt *time.Time, perhaps string) error {
	why := said.T(said.F("it was due to run %d times in the last hour, more than %d times its rate (%d an hour)", attempts+1, LoopFactor, rate), perhaps)
	reason := said.T("paused: ", why, ". Resume it with `", said.Cmd(Hooks.Name(), "resume", n.name), "`").String()
	n.paused.Store(&pause{PastRate: &why})
	run := droppedRun(queuedAt, reason)
	run.Outcome = runstatus.OutcomeSkipped
	return n.turnsAway(occ, run)
}

const MaxWaiting = 50

func (n *automation) turnsAwayWhatCantWait(context.Context, *App, tryAgain) (ownChange[*automation], error) {
	if late, tooMany := n.whatCantWait(time.Now()); len(late)+len(tooMany) == 0 {
		return nil, nil
	}
	return func(n *automation) error {
		var errs []error
		now := time.Now()
		late, tooMany := n.whatCantWait(now)
		for _, occ := range late {
			ago, _ := occ.Stale(now, 0)
			errs = append(errs, n.missesIt(occ, ago, nil))
		}
		for _, occ := range tooMany {
			rate := n.runnable().Config.Rate
			if attempts, _ := n.counted(now); n.isFarPast(rate, attempts) {
				return errors.Join(append(errs, n.pausesFor(occ, rate, attempts, nil, ""))...)
			}
			errs = append(errs, n.turnsAwayCounted(occ, nil, fmt.Sprintf("%d runs of it were waiting already", MaxWaiting)))
		}
		return errors.Join(errs...)
	}, nil
}

func (n *automation) whatCantWait(now time.Time) (late, tooMany []occurrence.Actual) {
	def, waiting := n.runnable(), n.toDo().items.Waiting()
	if def == nil || len(waiting) == 0 || n.history().cantBeSaved() {
		return nil, nil
	}
	room := MaxWaiting
	if !n.hasNow(func(r *history.Entry) bool { return r.Began() && !r.Ended() }) {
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

func (n *automation) missesIt(occ occurrence.Actual, late time.Duration, queuedAt *time.Time) error {
	log, reason := occ.MissedText(late)
	logf("%s: %s", n.name, log)
	run := droppedRun(queuedAt, reason)
	if queuedAt == nil {
		run.StartedAt = occ.At()
	}
	return n.puts(occ, history.Entry{Run: run})
}

func (n *automation) turnsAway(occ occurrence.Actual, run runstatus.Run) error {
	logf("%s: %s: %s", n.name, occ.ID(), run.Reason)
	return n.puts(occ, history.Entry{Run: run})
}

func (n *automation) turnsAwayCounted(occ occurrence.Actual, queuedAt *time.Time, why string) error {
	logf("%s: dropped %s: %s", n.name, occ.ID(), why)
	return n.puts(occ, history.Entry{Run: droppedRun(queuedAt, "not run: "+why), Counted: true})
}

func (n *automation) turnsAwayWhatWaits(why string) (some bool, err error) {
	err = n.g.writer.apply(&changeOf[*automation]{n, func(n *automation) (err error) {
		for _, i := range n.toDo().items.Waiting() {
			if left, _ := n.leftOf(i); !left.IsOver() {
				err = errors.Join(err, n.turnsAway(left.For(n.name), stoppedWaiting(&i.Since, why)))
				some = true
			}
		}
		return err
	}})
	return some, err
}

func (n *automation) puts(occ occurrence.Actual, e history.Entry) error {
	e.Run, e.Events = forOccurrence(e.Run, occ), occ.Observed()
	n.notes(e)
	return nil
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
	for _, r := range n.runsNow() {
		count(r)
	}
	n.history().runs.EachKept(func(e *history.Entry) {
		if !n.hasNow(func(r *history.Entry) bool { return r.ID == e.ID }) {
			count(e)
		}
	})
	return attempts, started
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

func (n *automation) jobFor(why occurrence.Actual, asked any) *dispatch.Job {
	ask, _ := asked.(*runAsk)
	return &dispatch.Job{Why: why, Way: n.way(why), Work: n.runFor(why, ask)}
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

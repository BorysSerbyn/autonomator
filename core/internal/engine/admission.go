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
	return !i.IsOver() && n.whyNot(i, unread, nil) == nil
}

type turnedAway struct {
	occ    occurrence.Actual
	line   history.Entry
	log    string
	paused *pause
}

func notRun(occ occurrence.Actual, run runstatus.Run) *turnedAway {
	return &turnedAway{occ: occ, line: history.Entry{Run: run}, log: run.Reason}
}

func (t *turnedAway) counts() *turnedAway {
	t.line.Counted = true
	return t
}

func itMissed(occ occurrence.Actual, late time.Duration, queuedAt *time.Time) *turnedAway {
	log, reason := occ.MissedText(late)
	is := notRun(occ, droppedRun(queuedAt, reason))
	if is.log = log; queuedAt == nil {
		is.line.StartedAt = occ.At()
	}
	return is
}

func (n *automation) whyNot(i todo.Item, unread error, queuedAt *time.Time) *turnedAway {
	occ, now, rd := i.For(n.name), time.Now(), n.assess()
	late, stale := occ.Stale(now, rd.Config.Staleness)
	switch {
	case unread != nil:
		is := notRun(occ, droppedRun(queuedAt, "not run: it may have run already, as the run history since then can't be read"))
		is.log += ": " + unread.Error()
		return is
	case rd.off() != "":
		reason := "not run: " + rd.off() + " while it waited for its turn"
		if past := n.pastRate(); past != nil {
			reason += ", as " + past.String()
		}
		return notRun(occ, stoppedWaiting(queuedAt, reason))
	case stale:
		return itMissed(occ, late, queuedAt)
	}
	attempts, started := n.history().counted(now)
	rate, over := rd.Config.Rate, n.overLimit()
	switch {
	case isFarPast(rate, attempts+1):
		why := dueTooOften(rate, attempts+1, "; its action may be setting it off again (a loop)")
		is := notRun(occ, skippedRun(queuedAt, said.T("paused: ", why, ". Resume it with `", said.Cmd(Hooks.Name(), "resume", n.name), "`").String()))
		is.paused = &pause{PastRate: &why}
		return is
	case rate > 0 && started >= rate:
		return notRun(occ, droppedRun(queuedAt, fmt.Sprintf("not run: it already ran %d times in the last hour (its rate)", rate))).counts()
	case rd.Config.UsesModel && over != "":
		return notRun(occ, skippedRun(queuedAt, over)).counts()
	}
	return nil
}

func isFarPast(rate, times int) bool { return rate > 0 && times > LoopFactor*rate }

func dueTooOften(rate, times int, perhaps string) said.Text {
	return said.T(said.F("it was due to run %d times in the last hour, more than %d times its rate (%d an hour)", times, LoopFactor, rate), perhaps)
}

const MaxWaiting = 50

func (n *runHistory) turnsAwayWhatCantWait(context.Context, *App, tryAgain) (ownChange[*runHistory], error) {
	of := n.g.automation(n.name)
	if of == nil {
		return nil, nil
	}
	if away, tooMany := of.whatCantWait(time.Now()); len(away)+len(tooMany) == 0 {
		return nil, nil
	}
	return func(n *runHistory) error {
		now := time.Now()
		away, tooMany := of.whatCantWait(now)
		if of.pausesFor(tooMany, now) == nil {
			away = append(away, tooMany...)
		}
		var errs []error
		for _, is := range away {
			errs = append(errs, n.turnsAway(is))
		}
		return errors.Join(errs...)
	}, nil
}

func (n *automation) pausesWhenDueTooOften(context.Context, *App, tryAgain) (ownChange[*automation], error) {
	now := time.Now()
	_, tooMany := n.whatCantWait(now)
	is := n.pausesFor(tooMany, now)
	if is == nil || !n.enabled() {
		return nil, nil
	}
	return func(n *automation) error { return n.paused.holds(*is) }, nil
}

func (n *automation) pausesFor(tooMany []*turnedAway, now time.Time) *pause {
	if len(tooMany) == 0 {
		return nil
	}
	attempts, _ := n.history().counted(now)
	rate, times := n.runnable().Config.Rate, attempts+len(tooMany)
	if !isFarPast(rate, times) {
		return nil
	}
	return &pause{PastRate: new(dueTooOften(rate, times, ""))}
}

func (n *automation) whatCantWait(now time.Time) (away, tooMany []*turnedAway) {
	def, waiting := n.runnable(), n.toDo().items.Waiting()
	if n.history().cantBeSaved() {
		return nil, nil
	}
	away = n.passedOver()
	if def == nil || len(waiting) == 0 {
		return away, nil
	}
	var stale []*turnedAway
	room := MaxWaiting
	if !n.hasNow(func(r *history.Entry) bool { return r.Began() && !r.Ended() }) {
		room++
	}
	for _, i := range waiting {
		late, isStale := i.For(n.name).Stale(now, def.Config.Staleness)
		if !isStale && len(waiting) <= MaxWaiting && len(i.Events) <= occurrence.MaxBatch {
			continue
		}
		left, unread := n.leftOf(i)
		_, pastBatch := left.For(n.name).Latest(occurrence.MaxBatch)
		switch {
		case left.IsOver() || unread != nil:
		case isStale:
			stale = append(stale, itMissed(left.For(n.name), late, nil))
		case room == 0:
			tooMany = append(tooMany, notRun(left.For(n.name), oneTooMany(MaxWaiting, "runs")).counts())
		default:
			if room--; !pastBatch.Empty() {
				stale = append(stale, notRun(pastBatch, oneTooMany(occurrence.MaxBatch, "events")))
			}
		}
	}
	if len(stale)+len(tooMany) > 0 && n.assess().off() != "" {
		return away, nil
	}
	return append(away, stale...), tooMany
}

func (n *automation) passedOver() (away []*turnedAway) {
	for _, i := range n.toDo().items.All() {
		if left, _ := n.leftOf(i); i.PassedOver && !left.IsOver() {
			away = append(away, wasPassedOver(left.For(n.name)))
		}
	}
	return away
}

func wasPassedOver(occ occurrence.Actual) *turnedAway {
	is := notRun(occ, droppedRun(nil, "not run"))
	at := occ.At()
	is.line.StartedAt, is.line.FinishedAt, is.line.StandsAlone = at, &at, true
	return is
}

func oneTooMany(most int, of string) runstatus.Run {
	return droppedRun(nil, fmt.Sprintf("not run: %d %s of it were waiting already", most, of))
}

func (n *automation) turnsAwayWhatWaits(why string) (some bool, err error) {
	err = n.g.writer.apply(&changeOf[*runHistory]{n.history(), func(of *runHistory) (err error) {
		for _, i := range n.toDo().items.Waiting() {
			if left, _ := n.leftOf(i); !left.IsOver() {
				err = errors.Join(err, of.turnsAway(notRun(left.For(n.name), stoppedWaiting(&i.Since, why))))
				some = true
			}
		}
		return err
	}})
	return some, err
}

func (n *runHistory) turnsAway(is *turnedAway) error {
	logf("%s: %s: %s", n.name, is.occ.ID(), is.log)
	e := is.asALine()
	if of := n.g.automation(n.name); of != nil && !e.StandsAlone {
		_, alone := of.standsAlone()
		e.StandsAlone = alone || of.runnable() == nil
	}
	return n.filesAnEnd(e)
}

func (is *turnedAway) asALine() history.Entry {
	e := is.line
	e.Run, e.Events = forOccurrence(e.Run, is.occ), is.occ.Observed()
	return e
}

func (n *runHistory) counted(now time.Time) (attempts, started int) {
	n.runs.EachKept(func(e *history.Entry) {
		if e.Counted && now.Sub(e.StartedAt) < rateWindow {
			attempts++
			if e.Outcome.Started() {
				started++
			}
		}
	})
	return attempts, started
}

func untilFullyAwake(ctx context.Context, name string, waits func()) bool {
	if sysenv.FullyAwake() {
		return true
	}
	logf("%s: waiting for the computer to wake fully (it's in a maintenance wake)", name)
	waits()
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

func skippedRun(queuedAt *time.Time, reason string) runstatus.Run {
	run := droppedRun(queuedAt, reason)
	run.Outcome = runstatus.OutcomeSkipped
	return run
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
	w := dispatch.Way{OnlyLatest: why.Origin() == occurrence.OnEvent}
	if def := n.runnable(); def != nil {
		w.OneAtATime = def.Config.Queued
		if why.Origin() == occurrence.OnEvent {
			w.StaleAfter = def.Config.Staleness
		}
	}
	return w
}

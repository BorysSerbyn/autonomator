package engine

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

const LoopFactor = 3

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

func (r *automationRun) whyNot(def *automationDefinition, due occurrence.Actual, unread error) (away *turnedAway, waits bool) {
	n, now, c := r.n, time.Now(), def.Config
	late, stale := due.Stale(now, c.Staleness)
	switch {
	case unread != nil:
		is := notRun(due, droppedRun(r.queuedAt, "not run: it may have run already, as the run history since then can't be read"))
		is.log += ": " + unread.Error()
		return is, false
	case stale:
		return itMissed(due, late, r.queuedAt), false
	}
	attempts, over := n.history().attempts(now), n.overLimit()
	switch {
	case !r.missed && isFarPast(c.Rate, attempts+1):
		why := dueTooOften(c.Rate, attempts+1, "; its action may be setting it off again (a loop)")
		is := notRun(due, skippedRun(r.queuedAt, said.T("paused: ", why, ". Resume it with `", said.Cmd(Hooks.Name(), "resume", n.name), "`").String()))
		is.paused = &pause{PastRate: &why}
		return is, false
	case !n.isWithin(c.Rate, now) && (r.missed || attempts < c.Rate):
		return nil, true
	case !n.isWithin(c.Rate, now):
		return notRun(due, droppedRun(r.queuedAt, fmt.Sprintf("not run: it already ran %d times in the last hour (its rate)", c.Rate))).counts(), false
	case c.UsesModel && over != "":
		return notRun(due, skippedRun(r.queuedAt, over)).counts(), false
	}
	return nil, false
}

func (n *automation) mayRunByItself() bool {
	def := n.runnable()
	return !n.g.Stops() && def != nil && n.mayRun(def, false) == nil && n.isReady() && !n.history().cantBeSaved()
}

func (n *automation) isWithin(rate int, now time.Time) bool {
	return rate == 0 || n.history().started(now) < rate
}

func isFarPast(rate, times int) bool { return rate > 0 && times > LoopFactor*rate }

func dueTooOften(rate, times int, perhaps string) said.Text {
	return said.T(said.F("it was due to run %d times in the last hour, more than %d times its rate (%d an hour)", times, LoopFactor, rate), perhaps)
}

const turnedAwayAtOnce = 100

func aFew(away []*turnedAway) (few []*turnedAway, more bool) {
	return away[:min(len(away), turnedAwayAtOnce)], len(away) > turnedAwayAtOnce
}

func (n *runHistory) turnsAwayWhatWontRun(on looper.Turn) (looper.Change[*runHistory], error) {
	of := n.g.automation(n.name)
	if of == nil || n.cantBeSaved() || len(of.wontRun(time.Now())) == 0 {
		return nil, nil
	}
	return func(w looper.Write, n *runHistory) error {
		away, more := aFew(of.wontRun(time.Now()))
		if more {
			on.Again(time.Millisecond)
		}
		return n.turnsAwayEach(w, away)
	}, nil
}

func (n *automation) wontRun(now time.Time) (away []*turnedAway) {
	if of, why := n.letsGoOf(); why != "" {
		away = n.awayWith(of, n.wasTurnedOff(why))
	}
	def := n.whileOn()
	if def == nil {
		return away
	}
	is := n.owes()
	away = append(away, n.passesOver(is.times)...)
	for _, what := range is.each(n.name, def.Config.Batch) {
		if late, stale := what.Stale(now, def.Config.Staleness); stale {
			away = append(away, itMissed(what, late, nil))
		}
	}
	return away
}

func (n *automation) wasTurnedOff(off string) string {
	reason := "not run: " + off + " while it waited for its turn"
	if past := n.pastRate(); past != nil {
		reason += ", as " + past.String()
	}
	return reason
}

func (n *automation) passesOver(times []time.Time) (away []*turnedAway) {
	if _, alone := n.standsAlone(); !alone || len(times) == 0 {
		return nil
	}
	jobs := n.jobs()
	goesFor := func(at time.Time) bool {
		return slices.ContainsFunc(jobs, func(j itsJob) bool { return j.Goes() && j.Why.IsATime() && j.Why.At().Equal(at) })
	}
	for _, at := range times[:len(times)-1] {
		if goesFor(at) {
			break
		}
		away = append(away, wasPassedOver(occurrence.At(n.name, occurrence.OnEvent, at)))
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

func (n *runHistory) turnsAwayEach(w looper.Write, away []*turnedAway) error {
	for _, is := range away {
		if err := n.turnsAway(w, is); err != nil {
			return err
		}
	}
	n.g.queue.LetsGoOfWhatsOver(w, automationKey+n.name)
	return nil
}

func (n *runHistory) turnsAway(w looper.Write, is *turnedAway) error {
	logf("%s: %s: %s", n.name, is.occ.ID(), is.log)
	e := is.asALine()
	if of := n.g.automation(n.name); of != nil && !e.StandsAlone {
		_, alone := of.standsAlone()
		e.StandsAlone = alone || of.runnable() == nil
	}
	return n.filesAnEnd(w, e)
}

func (n *automation) turnsAwayAndPauses(w looper.Write, away ...*turnedAway) error {
	for _, is := range away {
		if err := n.history().turnsAway(w, is); err != nil {
			return err
		}
		if is.paused != nil {
			n.paused.Store(w, is.paused)
		}
	}
	return nil
}

func (t *turnedAway) asALine() history.Entry {
	e := t.line
	e.Run, e.Events = forOccurrence(e.Run, t.occ), t.occ.Observed()
	return e
}

func (n *runHistory) attempts(now time.Time) int {
	return n.withinTheHour(now, func(e *history.Entry) bool { return e.Counted })
}

func (n *runHistory) started(now time.Time) int {
	return n.withinTheHour(now, func(e *history.Entry) bool { return e.IsDue() && tookTime(*e) })
}

func (n *runHistory) withinTheHour(now time.Time, are func(*history.Entry) bool) (times int) {
	n.runs().EachKept(func(e *history.Entry) {
		if ago := now.Sub(e.StartedAt); ago < rateWindow && ago > -theClockIsSetBackBy && are(e) {
			times++
		}
	})
	return times
}

func untilFullyAwake(ctx context.Context, name string, waits func()) bool {
	if sysenv.FullyAwake() {
		return true
	}
	logf("%s: waiting for the computer to wake fully (it's in a maintenance wake)", name)
	waits()
	return sysenv.UntilFullyAwake(ctx) && sysenv.Wait(ctx, WakeSettle)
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

func (n *automation) jobFor(why occurrence.Actual, asked any) looper.Job {
	ask, _ := asked.(*runAsk)
	return n.runFor(why, ask).asAJob()
}

func (r *automationRun) asAJob() looper.Job {
	return r.g.queue.Job(r.n.Key(), r.occ, r.n.way(r.occ), r)
}

func (n *automation) way(why occurrence.Actual) looper.Way {
	isDue := why.Origin() == occurrence.OnEvent
	w := looper.Way{OnlyLatest: why.IsATime(), AfterOthers: why.CatchesUp()}
	if def := n.runnable(); def != nil {
		if w.OneAtATime = def.Config.Queued; isDue {
			w.InBatches, w.StaleAfter = def.Config.Batch && !why.IsATime(), def.Config.Staleness
		}
	}
	return w
}

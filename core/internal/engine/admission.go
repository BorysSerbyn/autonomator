package engine

import (
	"fmt"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

const (
	LoopFactor   = 3
	MostWait     = 50
	mostWhileRed = 1000
)

type itsRun struct {
	occ     occurrence.Actual
	line    *history.Entry
	with    *automationDefinition
	started time.Time
	ended   bool
}

func (is itsRun) hasStarted() bool { return !is.started.IsZero() && !is.ended }

func (n *automation) takesIn(due occurrence.Actual, missed bool, unread error) looper.Job {
	return n.g.queue.Job(func(w looper.Write) error {
		due, def := n.lessWhatItHas(due), n.whileOn()
		if due.Empty() || def == nil {
			return nil
		}
		if j, waits := n.waitsToTakeAlong(due); waits && unread == nil {
			n.takesAlong(w, j, due)
			return nil
		}
		r := n.runFor(nil)
		r.missed = missed
		held := n.holdsUp(r)
		away, later := n.whyNot(def, due, missed, held != "", unread)
		if away != nil || later {
			n.turnsAwayOnceItCan(w, away)
			return nil
		}
		r.entry.Counted = held == ""
		n.queues(w, r, due, held)
		return nil
	})
}

func (n *automation) lessWhatItHas(due occurrence.Actual) occurrence.Actual {
	var has []occurrence.Actual
	for _, j := range n.jobs() {
		if r := runIn(j); r != nil && r.isDue() {
			has = append(has, j.Is.occ)
		}
	}
	if due.IsATime() {
		_, ran := n.history().latestTime(due.At().Add(-time.Nanosecond), due.At())
		if ran != "" || slices.ContainsFunc(has, func(of occurrence.Actual) bool {
			return of.IsATime() && !due.At().After(of.At()) && !of.At().After(time.Now())
		}) {
			return occurrence.Actual{}
		}
		return due
	}
	return occurrence.Of(n.name, due.Origin(), slices.DeleteFunc(due.Observed(), func(ev occurrence.Observed) bool {
		return n.history().ranLately(ev) || slices.ContainsFunc(has, func(of occurrence.Actual) bool { return slices.ContainsFunc(of.Observed(), ev.Is) })
	})...)
}

func (n *automation) waitsToTakeAlong(due occurrence.Actual) (waits itsJob, some bool) {
	def := n.runnable()
	for _, j := range n.jobs() {
		if r := runIn(j); r != nil && r.isDue() && j.HasntStarted() && j.Is.occ.IsATime() == due.IsATime() && (due.IsATime() || def.Config.Batch) {
			return j, true
		}
	}
	return waits, false
}

func (n *automation) takesAlong(w looper.Write, j itsJob, due occurrence.Actual) {
	if !due.IsATime() {
		all, older := j.Is.occ.And(due).Latest(occurrence.MaxBatch)
		if !older.Empty() {
			n.turnsAwayOnceItCan(w, notRun(older, oneTooMany(occurrence.MaxBatch, "events")))
		}
		due = all
	}
	as := j.Is.line.Run
	as.ID = ""
	line := n.history().named(*runIn(j).live(as, due))
	n.g.queue.Says(w, j.Name, itsRun{occ: due, line: &line})
}

func (n *automation) queues(w looper.Write, r *automationRun, of occurrence.Actual, held string) {
	now := time.Now()
	line := n.history().named(*r.live(runstatus.Run{StartedAt: now, QueuedAt: &now, Outcome: runstatus.OutcomeQueued}, of))
	r.name = line.ID
	is := itsRun{occ: of, line: &line}
	if r.dryRun {
		for r.name += "-dry-run"; n.hasAJobNamed(r.name); r.name += "-too" {
		}
		is.line = nil
	}
	if is.line != nil {
		is.line = waitingFor(held, line)
	}
	n.g.queue.Queues(w, looper.Queued[itsRun]{Of: n.Key(), Name: r.name, Way: n.way(r, of), Work: r, Is: is, Held: held})
}

func (n *automation) way(r *automationRun, of occurrence.Actual) looper.Way {
	is, def := looper.Way{AfterOthers: r.gap != nil}, n.runnable()
	if def == nil {
		return is
	}
	is.OneAtATime = def.Config.Queued
	switch since := occurrence.Earlier(of.Earliest(), time.Now()); {
	case r.gap != nil:
		is.SoonestBy = since
	case r.isDue() && def.Config.Staleness != 0:
		is.SoonestBy = since.Add(def.Config.Staleness)
	}
	return is
}

func (n *automation) whyNot(def *automationDefinition, due occurrence.Actual, missed, isRed bool, unread error) (away *turnedAway, later bool) {
	now, c := time.Now(), def.Config
	late, stale := due.Stale(now, c.Staleness)
	switch {
	case unread != nil:
		is := notRun(due, droppedRun("not run: it may have run already, as the run history since then can't be read"))
		is.log += ": " + unread.Error()
		return is, false
	case stale:
		return itMissed(due, late), false
	}
	came, went := n.withinTheHour(now)
	switch {
	case isRed:
	case missed && !isWithin(c.Rate, went):
		return nil, true
	case !missed && isFarPast(c.Rate, came+1):
		why := dueTooOften(c.Rate, came+1, "; its action may be setting it off again (a loop)")
		is := notRun(due, skippedRun(said.T("paused: ", why, ". Resume it with `", said.Cmd(Hooks.Name(), "resume", n.name), "`").String()))
		is.paused = &pause{PastRate: &why}
		return is, false
	case !isWithin(c.Rate, went):
		return notRun(due, droppedRun(fmt.Sprintf("not run: it was already due %d times in the last hour (its rate)", c.Rate))).countsUnless(isRed), false
	}
	if over := n.overLimit(); c.UsesModel && over != "" {
		return notRun(due, skippedRun(over)).countsUnless(isRed), false
	}
	most := MostWait
	if isRed {
		most = mostWhileRed
	}
	if n.howManyWait() >= most {
		return notRun(due, oneTooMany(most, "runs")).countsUnless(isRed), false
	}
	return nil, false
}

func isWithin(rate, times int) bool { return rate == 0 || times < rate }

func isFarPast(rate, times int) bool { return rate > 0 && times > LoopFactor*rate }

func dueTooOften(rate, times int, perhaps string) said.Text {
	return said.T(said.F("it was due to run %d times in the last hour, more than %d times its rate (%d an hour)", times, LoopFactor, rate), perhaps)
}

func (n *automation) withinTheHour(now time.Time) (came, went int) {
	n.history().runs().EachKept(func(e *history.Entry) {
		if ago := now.Sub(e.CameAt()); ago >= rateWindow || ago <= -theClockIsSetBackBy || !e.Counted {
			return
		}
		if came++; tookTime(*e) {
			went++
		}
	})
	for _, j := range n.jobs() {
		if r := runIn(j); r != nil && r.entry.Counted && j.Is.started.IsZero() && !j.Is.ended && now.Sub(j.Came) < rateWindow {
			came, went = came+1, went+1
		}
	}
	return came, went
}

func (n *automation) howManyWait() (many int) {
	for _, j := range n.jobs() {
		if r := runIn(j); r != nil && r.isDue() && !j.HasItsTurn() {
			many++
		}
	}
	return many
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

func (t *turnedAway) countsUnless(isRed bool) *turnedAway {
	t.line.Counted = !isRed
	return t
}

func itMissed(occ occurrence.Actual, late time.Duration) *turnedAway {
	log, reason := occ.MissedText(late)
	is := notRun(occ, droppedRun(reason))
	is.log, is.line.StartedAt = log, occ.At()
	return is
}

func wasPassedOver(occ occurrence.Actual) *turnedAway {
	is := notRun(occ, droppedRun("not run"))
	at := occ.At()
	is.line.StartedAt, is.line.FinishedAt, is.line.StandsAlone = at, &at, true
	return is
}

func oneTooMany(most int, of string) runstatus.Run {
	return droppedRun(fmt.Sprintf("not run: %d %s of it were waiting already", most, of))
}

func (n *automation) turnsAway(w looper.Write, each ...*turnedAway) error {
	for _, is := range each {
		if err := n.history().filesAnEnd(w, n.history().lineOf(is)); err != nil {
			return err
		}
	}
	return nil
}

func (n *automation) turnsAwayOnceItCan(w looper.Write, is *turnedAway) {
	if is == nil {
		return
	}
	if n.history().filesOnceItCan(w, n.history().lineOf(is)); is.paused != nil {
		n.paused.Store(w, is.paused)
	}
}

func (n *runHistory) lineOf(is *turnedAway) history.Entry {
	logf("%s: %s: %s", n.name, is.occ.ID(), is.log)
	e := is.asALine()
	if of := n.g.automation(n.name); of != nil && !e.StandsAlone {
		_, alone := of.standsAlone()
		e.StandsAlone = alone || of.runnable() == nil
	}
	return e
}

func (t *turnedAway) asALine() history.Entry {
	e := t.line
	e.Run, e.Events = forOccurrence(e.Run, t.occ), t.occ.Observed()
	return e
}

func droppedRun(reason string) runstatus.Run {
	now := time.Now()
	return runstatus.Run{StartedAt: now, FinishedAt: &now, Outcome: runstatus.OutcomeMissed, Reason: reason}
}

func skippedRun(reason string) runstatus.Run {
	run := droppedRun(reason)
	run.Outcome = runstatus.OutcomeSkipped
	return run
}

func stoppedWaiting(reason string) runstatus.Run {
	run := droppedRun(reason)
	run.Outcome = runstatus.OutcomeStopped
	return run
}

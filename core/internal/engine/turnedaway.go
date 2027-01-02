package engine

import (
	"fmt"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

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

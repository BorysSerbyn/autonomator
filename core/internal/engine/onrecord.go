package engine

import (
	"cmp"
	"context"
	"errors"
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
	notStartedReason = "not run: the daemon stopped, or the run was cancelled, before its turn"
	cutByTheStop     = "not run: the app stopped while it waited for its turn"
)

var stoppedWhileWaiting = said.T("stopped on request (", said.Cmd("stop"), ") while waiting for its turn").String()

func (n *runHistory) putsItsRunsOnRecord(looper.Turn) (looper.Change[*runHistory], error) {
	of := n.g.automation(n.name)
	if of == nil || !slices.ContainsFunc(of.jobs(), isToBePutOnRecord) {
		return nil, nil
	}
	return func(w looper.Write, n *runHistory) error {
		for _, j := range of.jobs() {
			switch {
			case !isToBePutOnRecord(j):
			case j.Standing == looper.IsOver:
				n.putsItsEndOnRecord(w, of, j)
			default:
				n.putsItsStartOnRecord(w, of, j)
			}
		}
		return nil
	}, nil
}

func isToBePutOnRecord(j itsJob) bool {
	r := runIn(j)
	return r != nil && !j.Is.ended && (j.Standing == looper.IsAboutToStart && j.Is.started.IsZero() || j.Standing == looper.IsOver)
}

func (n *runHistory) putsItsStartOnRecord(w looper.Write, of *automation, j itsJob) {
	r := runIn(j)
	if !of.settlesAJob(w, j) {
		return
	}
	if !r.isPrepared() {
		of.holds(w, j, "what it runs with just changed")
		return
	}
	is := j.Is
	if r.gap != nil {
		is.occ = r.recalled
	}
	is.started, is.with = time.Now(), r.def
	err := of.turnsAway(w, r.turnsAwayFirst(is.occ)...)
	if err == nil && !r.dryRun {
		var line history.Entry
		run := r.running(is)
		if !r.lost.Empty() {
			run.ID = ""
		}
		line, err = n.files(w, *r.live(run, is.occ))
		is.line = &line
	}
	if err != nil {
		of.holdsOrGivesUp(w, j, "its run history can't be saved: "+innermost(err))
		return
	}
	r.lost = occurrence.Actual{}
	if r.occ, r.started, r.entry.ID = is.occ, is.started, j.Name; !r.dryRun {
		r.entry.ID = is.line.ID
	}
	n.g.queue.Says(w, j.Name, is)
}

func (r *automationRun) turnsAwayFirst(of occurrence.Actual) (away []*turnedAway) {
	if r.isDue() && of.IsATime() {
		away = r.n.passesOver(of.At())
	}
	if !r.lost.Empty() {
		is := notRun(r.lost, droppedRun(fmt.Sprintf("not run: %d events of its batch weren't kept", r.lost.Len())))
		is.line.AskedAt = &r.gap.asked
		away = append(away, is)
	}
	return away
}

func (n *runHistory) putsItsEndOnRecord(w looper.Write, of *automation, j itsJob) {
	r := runIn(j)
	run, some := r.howItEnded(j)
	r.ending = run
	n.g.queue.Says(w, j.Name, itsRun{occ: j.Is.occ, started: j.Is.started, ended: true})
	switch hit := r.entry.PlanLimit; {
	case r.dryRun && hit != nil:
		if on := n.g.provider(r.entry.Backend); on != nil {
			_ = on.hitUnrecorded.Holds(w, on.hitUnrecorded.Load().OrNone().OrLater(hit.Windows(*run.FinishedAt)))
		}
	case some && !r.dryRun:
		run.ID, run.QueuedAt = j.Is.line.ID, j.Is.line.QueuedAt
		n.filesOnceItCan(w, *r.live(run, j.Is.occ))
	}
}

func (r *automationRun) howItEnded(j itsJob) (run runstatus.Run, some bool) {
	var given givenUp
	var never cantRunAnyMore
	var forgotten notRecalled
	comesAgain := j.Is.occ.IsATime() || r.gap != nil
	switch why := j.Why; {
	case !r.started.IsZero() && r.ending.Outcome != "":
		return r.ending, true
	case !r.started.IsZero():
		_ = r.ends(nil, r.started, why)
		return r.ending, true
	case errors.Is(why, errNotDue), errors.As(why, &given):
		return run, false
	case errors.Is(why, looper.ErrStops) && r.byHand():
		return droppedRun(notStartedReason), true
	case errors.Is(why, looper.ErrStops):
		return stoppedWaiting(cutByTheStop), !comesAgain
	case errors.Is(why, ErrStopped):
		return stoppedWaiting(stoppedWhileWaiting), true
	case errors.As(why, &never):
		return stoppedWaiting(why.Error()), true
	case errors.As(why, &forgotten):
		return droppedRun("not run: " + why.Error()), true
	default:
		_ = r.ends(nil, cmp.Or(r.called, j.Came), why)
		return r.ending, true
	}
}

func (n *runHistory) filesOnceItCan(w looper.Write, e history.Entry) {
	if e, err := n.files(w, e); err != nil {
		n.toFile.Store(w, new(append(slices.Clone(pointers[*history.Entry](n.toFile.Load().each())), &e)))
	}
}

func (n *runHistory) triesToSave(w looper.Write) error {
	err := n.filed.Change(w, keptRuns.TriesToWrite)
	if n.unfiled.saved(w, n.name+"'s run history", err); err != nil || n.toFile.Load() == nil {
		return err
	}
	var errs []error
	n.toFile.Store(w, new(slices.DeleteFunc(slices.Clone(*n.toFile.Load()), func(e *history.Entry) bool {
		err := n.filesAnEnd(w, *e)
		errs = append(errs, err)
		return err == nil
	})))
	return errors.Join(errs...)
}

type isToBeSaved struct{ of *runHistory }

func (c isToBeSaved) asks(*graph) ([]*askedChange, error) {
	return asksOf(c.of, nil, func(w looper.Write, n *runHistory) error { return n.triesToSave(w) })
}

func (n *automation) canBeRecorded(ctx context.Context) error {
	if !n.history().cantBeSaved() {
		return nil
	}
	if _, err := n.g.heeds(ctx, isToBeSaved{n.history()}); err != nil {
		return errors.New("its run history can't be saved: " + innermost(err))
	}
	return nil
}

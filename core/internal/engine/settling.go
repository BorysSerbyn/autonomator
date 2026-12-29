package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/waits"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type settled struct {
	waited waits.Run
	left   waits.Run
	since  time.Time
	some   bool
	by     []runstatus.Run
}

func (n *automation) eachUnwritten(do func(*history.Entry)) {
	if n.history().cantBeSaved() {
		for _, e := range n.runsNow() {
			do(e)
		}
	}
}

func (n *automation) whatRanOfWhatWaits() []settled {
	waiting := n.waits.Runs()
	if len(waiting) == 0 {
		return nil
	}
	all, earliest := make([]settled, len(waiting)), waiting[0].Earliest()
	for i, r := range waiting {
		all[i] = settled{waited: r, left: r, since: r.Earliest(), some: true}
		earliest = occurrence.Earlier(earliest, all[i].since)
	}
	settle := func(e *history.Entry) {
		for i := range all {
			is := &all[i]
			if !e.Ended() || !is.some || e.StartedAt.Before(is.since) {
				continue
			}
			if left, some := leftBy(is.left, e); !some || len(left.Events) < len(is.left.Events) {
				is.left, is.some, is.by = left, some, append(is.by, e.Run)
			}
		}
	}
	if err := n.history().runs.Since(earliest, settle); err != nil {
		logf("%s: what it ran since %s can't all be read: %v", n.name, earliest.Format(time.RFC3339), err)
	}
	n.eachUnwritten(settle)
	return slices.DeleteFunc(all, func(is settled) bool { return len(is.by) == 0 })
}

func (n *automation) whatRanOfItsGaps() (runs []runstatus.Run) {
	if len(n.gaps.Shown()) == 0 {
		return nil
	}
	look := func(e *history.Entry) {
		if e.Ended() && n.eachRunCounts(e.Run) && n.gaps.Lacks(e.Run) {
			runs = append(runs, e.Run)
		}
	}
	n.history().runs.EachKept(look)
	n.eachUnwritten(look)
	if c := n.gaps.CatchingUp(); c != nil && time.Since(c.StartedAt) > rateWindow {
		if err := n.history().runs.Since(c.StartedAt, look); err != nil {
			logf("%s: what it ran since it began to catch up can't all be read: %v", n.name, err)
		}
	}
	return runs
}

func (n *automation) eachRunCounts(run runstatus.Run) bool {
	_, alone := n.standsAlone()
	return alone || n.runnable() == nil || occurrence.CatchesUp(run.Origin)
}

func (n *automation) settlesWhatRan(_ context.Context, _ *App, again tryAgain) (ownChange[*automation], error) {
	its := n.history()
	written := func(t *turn) bool { return its.hasItsEnd(&t.Entry) }
	if !n.hasTurn(written) && len(n.whatRanOfWhatWaits())+len(n.whatRanOfItsGaps()) == 0 {
		return nil, nil
	}
	return func(n *automation) error {
		var errs []error
		for _, is := range n.whatRanOfWhatWaits() {
			errs = append(errs, n.settles(is))
		}
		for _, run := range n.whatRanOfItsGaps() {
			if n.gaps.Lacks(run) {
				errs = append(errs, n.gaps.Ended(run))
			}
		}
		err := errors.Join(errs...)
		if n.filed(err); err != nil {
			again(fileAgain)
		}
		n.forgetsTurns(written)
		return nil
	}, nil
}

func (n *automation) settles(is settled) error {
	for _, run := range is.by {
		if !n.eachRunCounts(run) {
			continue
		}
		if err := n.gaps.Ended(run); err != nil {
			return err
		}
	}
	if !is.some {
		return n.waits.Drop(is.waited)
	}
	return n.waits.Keep(is.left)
}

func (n *automation) asksForWhatsLeft(*App) task {
	if n.history().cantBeSaved() {
		return task{}
	}
	var evs []occurrence.Observed
	for _, r := range n.waits.Runs() {
		if left, due, _ := n.stillDue(r); due {
			evs = append(evs, askingForWhatWaits(n.name, left))
		}
	}
	for _, gap := range n.gaps.Taken() {
		if owed, _ := n.stillOwed(gap); owed {
			evs = append(evs, askingToCatchUp(n.name, gap))
		}
	}
	if n.hasCaughtUp() {
		evs = append(evs, askingToCatchUp(n.name, runstatus.Gap{}))
	}
	if len(evs) == 0 {
		return task{}
	}
	return task{do: func(ctx context.Context) error {
		n.g.heard(ctx, whatsAskedFor, evs...)
		return nil
	}}
}

func (n *automation) prune(context.Context, *App, tryAgain) (ownChange[*automation], error) {
	stale, err := n.staleGaps(time.Now())
	place := n.place().PastItsRuns(n.resumes)
	on, was := place.Listening, n.place().Listening
	if len(stale) == 0 && (on == nil || on.Since.Equal(was.Since)) {
		return nil, err
	}
	return func(n *automation) error {
		n.moveTo(n.place().PastItsRuns(n.resumes))
		return n.gaps.Drop(stale...)
	}, err
}

package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func (n *automation) eachThatCantBeSaved(do func(*history.Entry)) {
	if n.history().cantBeSaved() {
		for _, e := range n.runsNow() {
			do(e)
		}
	}
}

func (n *automation) whatRanOfWhatWaits() []whatsLeft {
	all, err := whatsLeftOf(n.waits.Runs(), func(since time.Time, each func(*history.Entry)) error {
		ended := func(e *history.Entry) {
			if e.Ended() {
				each(e)
			}
		}
		n.eachThatCantBeSaved(ended)
		return n.history().runs.Since(since, ended)
	})
	if err != nil {
		logf("%s: what it ran of what waits can't all be read: %v", n.name, err)
	}
	return slices.DeleteFunc(all, func(is whatsLeft) bool { return len(is.by) == 0 })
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
	n.eachThatCantBeSaved(look)
	n.history().runs.EachKept(look)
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

func (n *automation) crossesOffWhatRan(_ context.Context, _ *App, again tryAgain) (ownChange[*automation], error) {
	its := n.history()
	written := func(r *unwrittenRun) bool { return its.hasItsEnd(&r.Entry) }
	if !n.hasUnwritten(written) && len(n.whatRanOfWhatWaits())+len(n.whatRanOfItsGaps()) == 0 {
		return nil, nil
	}
	return func(n *automation) error {
		var errs []error
		for _, is := range n.whatRanOfWhatWaits() {
			errs = append(errs, n.crossesOff(is))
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
		n.forgetsRuns(written)
		return nil
	}, nil
}

func (n *automation) crossesOff(is whatsLeft) error {
	for _, run := range is.by {
		if !n.eachRunCounts(run) {
			continue
		}
		if err := n.gaps.Ended(run); err != nil {
			return err
		}
	}
	if !is.due {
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
	if len(evs) == 0 {
		return task{}
	}
	return task{do: func(ctx context.Context) error {
		n.g.heard(ctx, whatsAskedFor, evs...)
		return nil
	}}
}

func (n *automation) endsAFinishedCatchUp(*App) task {
	if c := n.gaps.CatchingUp(); c == nil || c.Left > 0 {
		return task{}
	}
	return task{noting: &catchUpEnded{Name: n.name}}
}

func (n *automation) prune(context.Context, *App, tryAgain) (ownChange[*automation], error) {
	stale, err := n.staleGaps(time.Now())
	was := n.place()
	is := was.PastItsRuns(n.resumes)
	if len(stale) == 0 && (is.Listening == nil || is.Listening.Since.Equal(was.Listening.Since)) {
		return nil, err
	}
	return func(n *automation) error {
		n.moveTo(n.place().PastItsRuns(n.resumes))
		return n.gaps.Drop(stale...)
	}, err
}

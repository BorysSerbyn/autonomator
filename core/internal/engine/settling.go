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

func (n *automation) letsGoOfWhatsWritten(context.Context, *App, tryAgain) (ownChange[*automation], error) {
	its := n.history()
	written := func(t *turn) bool { return its.hasItsEnd(t.Entry) }
	if !n.hasTurn(written) {
		return nil, nil
	}
	return func(n *automation) error {
		n.forgetsTurns(written)
		return nil
	}, nil
}

type settled struct {
	waited waits.Run
	left   waits.Run
	some   bool
	by     []runstatus.Run
}

func (n *automation) endedUnwritten() []history.Entry {
	if !n.history().cantBeSaved() {
		return nil
	}
	return slices.DeleteFunc(n.runsNow(), func(e history.Entry) bool { return !e.Ended() })
}

func (n *automation) whatRanOfWhatWaits() (all []settled) {
	unwritten := n.endedUnwritten()
	for _, r := range n.waits.Runs() {
		ran, err := n.history().runs.Since(r.Earliest())
		if err != nil {
			logf("%s: what it ran since %s can't all be read: %v", n.name, r.Earliest().Format(time.RFC3339), err)
		}
		is := settled{waited: r, left: r, some: true}
		for _, e := range slices.Concat(ran, unwritten) {
			if !e.Ended() || !is.some {
				continue
			}
			left, some := leftBy(is.left, e)
			if !some || len(left.Events) < len(is.left.Events) {
				is.left, is.some, is.by = left, some, append(is.by, e.Run)
			}
		}
		if len(is.by) > 0 {
			all = append(all, is)
		}
	}
	return all
}

func (n *automation) whatRanOfItsGaps() (runs []runstatus.Run) {
	if len(n.gaps.Shown()) == 0 {
		return nil
	}
	ran := append(n.history().runs.Kept(), n.endedUnwritten()...)
	if c := n.gaps.CatchingUp(); c != nil && time.Since(c.StartedAt) > rateWindow {
		since, err := n.history().runs.Since(c.StartedAt)
		if err != nil {
			logf("%s: what it ran since it began to catch up can't all be read: %v", n.name, err)
		}
		ran = append(ran, since...)
	}
	for _, e := range ran {
		if e.Ended() && n.eachRunCounts(e.Run) && n.gaps.Lacks(e.Run) {
			runs = append(runs, e.Run)
		}
	}
	return runs
}

func (n *automation) eachRunCounts(run runstatus.Run) bool {
	_, alone := n.standsAlone()
	return alone || n.runnable() == nil || occurrence.CatchesUp(run.Origin)
}

func (n *automation) settlesWhatRan(_ context.Context, _ *App, again tryAgain) (ownChange[*automation], error) {
	if len(n.whatRanOfWhatWaits())+len(n.whatRanOfItsGaps()) == 0 {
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

func (n *automation) asksForWhatWaits(*App) task {
	if n.history().cantBeSaved() {
		return task{}
	}
	var evs []occurrence.Observed
	for _, r := range n.waits.Runs() {
		if left, due, _ := n.stillDue(r); due {
			evs = append(evs, askingForWhatWaits(n.name, left))
		}
	}
	return n.asksFor(evs)
}

func (n *automation) asksFor(evs []occurrence.Observed) task {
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

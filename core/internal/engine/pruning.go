package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

func (g *graph) prunes[T thing](of T, d deed, prune deciding[T]) {
	g.controller(of, d, func(ctx context.Context, a *App, again tryAgain) (ownChange[T], error) {
		if !takenIn(g.config()) || !takenIn(of) {
			return nil, nil
		}
		return prune(ctx, a, again)
	}, aNewHour).unawaited = true
}

func pruneNotices(_ context.Context, a *App, _ tryAgain) (ownChange[*notifyTool], error) {
	aged, err := a.graph.agedNotices(a.notificationRetention(), time.Now())
	if len(aged) == 0 {
		return nil, err
	}
	return func(n *notifyTool) error { return n.notices().Drop(aged...) }, err
}

func (n *automation) prune(_ context.Context, a *App, _ tryAgain) (ownChange[*automation], error) {
	now := time.Now()
	var from time.Time
	if def := n.runnable(); def != nil && def.Config.gapWindow() != 0 {
		from = now.Add(-def.Config.gapWindow())
	}
	aged, unread := a.agedRuns(n.name, now, from)
	aged = slices.DeleteFunc(aged, func(id string) bool {
		return slices.ContainsFunc(n.automator.runs.Kept(), func(e history.Entry) bool { return stillOpen(e.Run) && e.ID == n.name+"/"+id })
	})
	stale, unlisted := n.staleGaps(now)
	err := errors.Join(unread, unlisted)
	if len(aged)+len(stale) == 0 {
		return nil, err
	}
	return func(n *automation) error {
		return errors.Join(n.dropRuns(aged), n.gaps.Drop(stale...))
	}, err
}

func (n *automation) dropRuns(ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	n.moveTo(n.place().PastItsRuns(n.resumes))
	return n.automator.runs.Drop(ids...)
}

func pruneGoneHistory(_ context.Context, a *App, _ tryAgain) (ownChange[*dataFolder], error) {
	gone := map[string][]string{}
	hooks, err := history.Hooks(a.Layout.History())
	for _, hook := range hooks {
		if a.graph.automation(hook) == nil {
			aged, unread := a.agedRuns(hook, time.Now(), time.Time{})
			if err = errors.Join(err, unread); len(aged) > 0 {
				gone[hook] = aged
			}
		}
	}
	if len(gone) == 0 {
		return nil, err
	}
	return func(*dataFolder) (err error) {
		for hook, aged := range gone {
			if a.graph.automation(hook) != nil {
				continue
			}
			runs, opened := history.Runs(a.Layout.History(), hook, archive.Keep[history.Entry]{})
			err = errors.Join(err, opened, runs.Drop(aged...))
		}
		return err
	}, err
}

func (a *App) agedRuns(hook string, now, catchUpFrom time.Time) ([]string, error) {
	vals := a.Settings()
	runs, opened := a.runsOf(hook)
	ids, read := history.Pruned(runs, history.Retention{Before: now.AddDate(0, 0, -vals.Int("history.retention-days")), Most: vals.Int("history.max-runs"), CatchUpFrom: catchUpFrom})
	return ids, errors.Join(opened, read)
}

func pruneLog[T thing](of T, log func(T) *stateAndLog) deciding[T] {
	return func(context.Context, *App, tryAgain) (ownChange[T], error) {
		if log(of).log() == (streams.Log{}) {
			return nil, nil
		}
		stale, err := log(of).log().Stale(time.Now())
		if len(stale) == 0 {
			return nil, err
		}
		return func(of T) error { return log(of).log().Drop(stale...) }, err
	}
}

func pruneSpend(_ context.Context, a *App, _ tryAgain) (ownChange[*backendNode], error) {
	spent, err := a.graph.backend().spends().Listed()
	var old []string
	for _, s := range spent {
		if time.Since(s.At) > usage.Week {
			old = append(old, s.ID)
		}
	}
	if len(old) == 0 {
		return nil, err
	}
	return func(n *backendNode) error { return n.spends().Drop(old...) }, err
}

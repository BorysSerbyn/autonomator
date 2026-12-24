package engine

import (
	"context"
	"errors"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

func pruneNotices(_ context.Context, a *App, _ dispatch.Due) ([]Mutation, error) {
	aged, err := a.graph.agedNotices(a.notificationRetention(), time.Now())
	if len(aged) == 0 {
		return nil, err
	}
	return []Mutation{&notificationsDropped{IDs: aged}}, err
}

func (n *automation) prune(_ context.Context, a *App, _ dispatch.Due) ([]Mutation, error) {
	now := time.Now()
	var from time.Time
	if def := n.runnable(); def != nil && def.Config.gapWindow() != 0 {
		from = now.Add(-def.Config.gapWindow())
	}
	pruned, err := a.agedRuns(n.name, now, from)
	stale, listed := n.staleGaps(now)
	if len(stale) > 0 {
		pruned = append(pruned, &gapsDropped{Name: n.name, IDs: stale})
	}
	return pruned, errors.Join(err, listed)
}

func pruneGoneHistory(_ context.Context, a *App, _ dispatch.Due) ([]Mutation, error) {
	var pruned []Mutation
	hooks, err := history.Hooks(a.Layout.History())
	for _, hook := range hooks {
		if a.graph.automation(hook) == nil {
			aged, unread := a.agedRuns(hook, time.Now(), time.Time{})
			pruned, err = append(pruned, aged...), errors.Join(err, unread)
		}
	}
	return pruned, err
}

func (a *App) agedRuns(hook string, now, catchUpFrom time.Time) ([]Mutation, error) {
	vals := a.Settings()
	runs, opened := a.runsOf(hook)
	ids, read := history.Pruned(runs, history.Retention{Before: now.AddDate(0, 0, -vals.Int("history.retention-days")), Most: vals.Int("history.max-runs"), CatchUpFrom: catchUpFrom})
	if len(ids) == 0 {
		return nil, errors.Join(opened, read)
	}
	return []Mutation{&runsDropped{Hook: hook, IDs: ids}}, errors.Join(opened, read)
}

func pruneLog(of *stateAndLog) mutating {
	return func(context.Context, *App, dispatch.Due) ([]Mutation, error) {
		if of.log() == (streams.Log{}) {
			return nil, nil
		}
		stale, err := of.log().Stale(time.Now())
		if len(stale) == 0 {
			return nil, err
		}
		return []Mutation{&streamEventsDropped{log: of.log(), ids: stale}}, err
	}
}

func pruneSpend(_ context.Context, a *App, _ dispatch.Due) ([]Mutation, error) {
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
	return []Mutation{&spendDropped{IDs: old}}, err
}

type spendDropped struct{ IDs []string }

func (c *spendDropped) apply(g *graph) (effect, error) {
	return changed(), g.backend().spends().Drop(c.IDs...)
}

type runsDropped struct {
	Hook string
	IDs  []string
}

func (c *runsDropped) apply(g *graph) (effect, error) {
	runs, err := g.app.runsOf(c.Hook)
	err = errors.Join(err, runs.Drop(c.IDs...))
	at, ticked := g.clock().ticked().UpTo(c.Hook)
	if n := g.automation(c.Hook); n != nil && ticked && n.listenedUpTo(at) {
		return changed(n), err
	}
	return changed(), err
}

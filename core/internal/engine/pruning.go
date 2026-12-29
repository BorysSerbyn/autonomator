package engine

import (
	"context"
	"slices"
	"time"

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

func (n *runHistory) prune(_ context.Context, a *App, _ tryAgain) (ownChange[*runHistory], error) {
	vals, now := a.Settings(), time.Now()
	keep := history.Retention{Before: now.AddDate(0, 0, -vals.Int("history.retention-days")), Most: vals.Int("history.max-runs")}
	var resumesFrom string
	if of := n.whose(); of != nil {
		keep.CatchUpFrom, resumesFrom = of.stillReads(now)
	}
	aged, err := history.Pruned(n.runs, keep)
	if len(aged) == 0 {
		return nil, err
	}
	stays := map[string]bool{resumesFrom: true}
	for _, e := range n.runs.Kept() {
		stays[e.ID] = !n.isDoneWith(e) || e.ID == resumesFrom
	}
	aged = slices.DeleteFunc(aged, func(id string) bool { return stays[n.name+"/"+id] })
	if len(aged) == 0 {
		return nil, err
	}
	return func(n *runHistory) error { return n.runs.Drop(aged...) }, err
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

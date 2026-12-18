package engine

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
)

const choresEvery = 30 * time.Second

func (g *graph) choring() *graph {
	top := g.top()
	wakes := watchingWakes(g.current().Layout)
	top.streams = append(top.streams, wakes)
	for _, h := range []*Hook{
		catchingUpAfterWaking(wakes),
		every("prune history", time.Hour, task(pruneHistory)),
		every("cap the daemon's log", 5*time.Minute, task(capDaemonLog)),
		every("keep apps open", choresEvery, task(keepingAppsOpen(&appKeeper{}))),
		every("reopen held apps", choresEvery, task(recoverHolds)),
		every("install updates", choresEvery, task(installUpdate)),
	} {
		top.owned = append(top.owned, &chore{ownedHook{h}})
	}
	top.owned = append(top.owned, g.mcpConnection())
	return g
}

type chore struct{ ownedHook }

func (n *chore) key() string { return "chore:" + n.hook.Name }

func keepingAppsOpen(k *appKeeper) func(ctx context.Context, a *App) error {
	return func(ctx context.Context, a *App) error { return k.keep(ctx, a, time.Now()) }
}

func pruneHistory(_ context.Context, a *App) error {
	if err := a.change(&notificationsPruned{At: time.Now()}); err != nil {
		return err
	}
	vals, err := a.Settings()
	if err != nil {
		return err
	}
	now := time.Now()
	return history.Prune(a.Layout.History(), history.Retention{Before: now.AddDate(0, 0, -vals.Int("history.retention-days")), Most: vals.Int("history.max-runs"),
		CatchUpFrom: func(hook string) time.Time {
			x, err := a.Runnable(hook)
			if err != nil {
				return time.Time{}
			}
			c, err := a.RunConfig(x)
			if err != nil || c.gapWindow() == 0 {
				return time.Time{}
			}
			return now.Add(-c.gapWindow())
		}})
}

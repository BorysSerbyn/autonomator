package engine

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type runHistory struct {
	appsOwn
	unsaved atomic.Pointer[string]
}

func newRunHistory() *runHistory {
	return &runHistory{appsOwn: appsOwn{every("prune history", time.Hour, task(pruneHistory))}}
}

func (g *graph) runHistory() *runHistory {
	n, _ := known(g, newRunHistory())
	return n
}

func (*runHistory) Name() string         { return "run history" }
func (*runHistory) Kind() runstatus.Kind { return runstatus.Kindless }

func (n *runHistory) Problems() []problem.Problem {
	out := n.appsOwn.Problems()
	if why := n.unsaved.Load(); why != nil && *why != "" {
		out = append(out, problem.Problem{What: said.T("a run's history can't be saved: " + *why), Severity: problem.Error})
	}
	return out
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

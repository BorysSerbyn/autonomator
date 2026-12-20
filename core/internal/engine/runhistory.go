package engine

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type runHistory struct {
	kindless
	unsaved atomic.Pointer[string]
}

func (g *graph) runHistory() *runHistory {
	n, _ := known(g, &runHistory{})
	return n
}

func (*runHistory) Name() string  { return "run history" }
func (n *runHistory) Key() string { return n.Name() }

func (n *runHistory) Problems() []problem.Problem {
	var out []problem.Problem
	if why := n.unsaved.Load(); why != nil && *why != "" {
		out = append(out, problem.Problem{What: said.T("a run's history can't be saved: " + *why), Severity: problem.Error})
	}
	return out
}

func pruneHistory(_ context.Context, a *App, _ dispatch.Due) ([]Mutation, error) {
	pruned := []Mutation{&notificationsPruned{At: time.Now()}}
	vals, err := a.Settings()
	if err != nil {
		return pruned, err
	}
	now := time.Now()
	return pruned, history.Prune(a.Layout.History(), history.Retention{Before: now.AddDate(0, 0, -vals.Int("history.retention-days")), Most: vals.Int("history.max-runs"),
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

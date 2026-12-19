package engine

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

const runHistoryKey = "run history"

type runHistory struct {
	unsaved atomic.Pointer[string]
	prunes  *Hook
}

func newRunHistory() *runHistory {
	return &runHistory{prunes: every("prune history", time.Hour, task(pruneHistory))}
}

func (g *graph) runHistory() *runHistory {
	n, _ := known(g, newRunHistory())
	return n
}

func (*runHistory) Name() string             { return runHistoryKey }
func (*runHistory) Key() string              { return runHistoryKey }
func (*runHistory) Target() runstatus.Target { return runstatus.Target{Action: "show-app"} }
func (*runHistory) Below() []statustree.Node { return nil }
func (*runHistory) Notifies() bool           { return false }
func (n *runHistory) ownHooks() []*Hook      { return []*Hook{n.prunes} }

func (n *runHistory) Problems() []problem.Problem {
	out := failedRun(n.prunes, problem.Attention)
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

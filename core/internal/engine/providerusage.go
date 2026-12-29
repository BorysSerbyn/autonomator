package engine

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

const PlanUsageMaxAge = 10 * time.Minute

func (a *App) measuredUsage(ctx context.Context, asked usageAsked, now time.Time) (usage.Report, error) {
	b := backendOver(asked.provider, asked.to, a.LLMEnv())
	return b.Usage().Measure(ctx, usage.Inputs{Now: now, PlanPath: a.Layout.PlanUsage(), MaxAge: PlanUsageMaxAge, Limits: asked.limits,
		Fetch: b.PlanUsage,
		Runs: func(since time.Time) ([]usage.Run, error) {
			return a.graph.spending().on(b.Name(), since), nil
		}})
}

type usageAsked struct {
	provider string
	to       api.Connection
	limits   usage.Limits
}

type measured struct {
	usage.Report
	by usageAsked
}

func (n *providerNode) usageAsked(def *providerDefinition) usageAsked {
	return usageAsked{n.name, def.API, def.Limits}
}

var measureUsage = func(ctx context.Context, a *App, asked usageAsked) (usage.Report, error) {
	return a.measuredUsage(ctx, asked, time.Now())
}

const (
	usageEvery = 5 * time.Minute
	usageTicks = occurrence.TickEvery
)

func (n *providerNode) readsItsUsage(ctx context.Context, a *App, j dispatch.Job) (ownChange[*providerNode], error) {
	def := n.definition.Load()
	if def == nil || !n.enabled() {
		return nil, nil
	}
	asked, now := n.usageAsked(def), time.Now()
	var planned, spent time.Time
	if info, err := os.Stat(a.Layout.PlanUsage()); err == nil {
		planned = info.ModTime()
	}
	if ss := a.graph.spending().kept(); len(ss) > 0 {
		spent = ss[len(ss)-1].StartedAt
	}
	readFor := fmt.Sprint(asked, planned.UnixNano(), spent.UnixNano())
	if !byHand(j) && !n.usage.Load().due(now, usageEvery, readFor) {
		return nil, nil
	}
	r, err := measureUsage(ctx, a, asked)
	if err != nil {
		return nil, err
	}
	return func(n *providerNode) error { return n.usage.holds(stamped[measured]{measured{r, asked}, readFor, now}) }, nil
}

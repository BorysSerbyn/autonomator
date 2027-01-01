package engine

import (
	"context"
	"fmt"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

const PlanUsageMaxAge = 10 * time.Minute

func (n *providerNode) measuredUsage(ctx context.Context, asked usageAsked, now time.Time) (usage.Measured, error) {
	b := registry.Of(asked.provider, asked.to, n.env())
	return b.Usage().Measure(ctx, usage.Inputs{Now: now, Plan: n.plan(), StatusLine: n.seen.Load().OrNone(), LimitsHit: n.limitsHit(), MaxAge: PlanUsageMaxAge, Limits: asked.limits,
		Fetch: b.PlanUsage,
		Runs: func(since time.Time) ([]usage.Run, error) {
			return n.g.spending().on(b.Name(), since), nil
		}})
}

type usageAsked struct {
	provider string
	to       api.Connection
	limits   usage.Limits
}

type measured struct {
	usage.Measured
	by usageAsked
}

func (n *providerNode) usageAsked(def *providerDefinition) usageAsked {
	return usageAsked{n.name, def.API, def.Limits}
}

var measureUsage = func(ctx context.Context, n *providerNode, asked usageAsked) (usage.Measured, error) {
	return n.measuredUsage(ctx, asked, time.Now())
}

func (n *providerNode) plan() (p usage.Plan) {
	if read := n.usage.Load(); read != nil {
		p = read.Value.Plan
	}
	return p
}

type hitInADryRun struct {
	usage.Windows
	provider string
}

func (c *hitInADryRun) apply(g *graph) error {
	n := g.provider(c.provider)
	if n == nil {
		return nil
	}
	return n.hitUnrecorded.holds(n.hitUnrecorded.Load().OrNone().OrLater(c.Windows))
}

func (n *providerNode) limitsHit() usage.Windows {
	hit := n.hitUnrecorded.Load().OrNone()
	n.g.eachRun(func(e *history.Entry) {
		if e.PlanLimit != nil && e.FinishedAt != nil && e.Backend == n.name {
			hit = hit.OrLater(e.PlanLimit.Windows(*e.FinishedAt))
		}
	})
	return hit
}

const (
	usageEvery = 5 * time.Minute
	usageTicks = occurrence.TickEvery
)

func (n *providerNode) readsItsUsage(ctx context.Context, a *App, by sequencer.Fired) (ownChange[*providerNode], error) {
	def := n.definition.Load()
	if def == nil || !n.enabled() {
		return nil, nil
	}
	asked, now := n.usageAsked(def), time.Now()
	var spent time.Time
	if ss := a.graph.spending().kept(); len(ss) > 0 {
		spent = ss[len(ss)-1].StartedAt
	}
	readFor := fmt.Sprint(asked, n.seen.Load().OrNone().Latest().UnixNano(), spent.UnixNano(), n.limitsHit().Latest().UnixNano())
	if mayKeepItsReading(n.usageReader, by) && !n.usage.Load().due(now, usageEvery, readFor) {
		return nil, nil
	}
	is, err := measureUsage(ctx, n, asked)
	if err != nil {
		return nil, err
	}
	return func(n *providerNode) error {
		return n.usage.holds(stamped[measured]{measured{is, asked}, readFor, now})
	}, nil
}

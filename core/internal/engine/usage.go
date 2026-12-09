package engine

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

// PlanUsageMaxAge is how old a reading of the Claude plan's usage may be
// before it's read again (Claude Code's usage source is itself rate limited).
const PlanUsageMaxAge = 10 * time.Minute

// Usage is the LLM usage limit now, as the backend in use means it: the
// Claude plan's usage against llm.usage-limit (claude-code, read from Claude
// Code when the last reading is older than PlanUsageMaxAge), API spend
// against the llm.budget.* budgets (api on Anthropic's API), or none (a backend with neither).
func (a *App) Usage(ctx context.Context, now time.Time) (usage.Report, error) {
	vals, err := a.Settings()
	if err != nil {
		return usage.Report{}, err
	}
	b, ok := registry.Get(vals.String("llm.backend"), a.LLMEnv())
	switch {
	case !ok || b.Usage() == usage.KindBudget:
		return apiBudget(a, vals, now)
	case b.Usage() == usage.KindNone:
		return usage.Report{Kind: usage.KindNone, Windows: []usage.Window{}}, nil
	}
	plan, err := usage.Refresh(a.Layout.PlanUsage(), PlanUsageMaxAge, now, func() ([]usage.Limit, error) {
		return b.PlanUsage(ctx)
	})
	if err != nil {
		return usage.Report{}, err
	}
	return usage.AssessPlan(plan, vals.Float("llm.usage-limit"), now), nil
}

// apiBudget is what runs on Anthropic's API spent, from the run history, against the budgets.
func apiBudget(a *App, vals settings.Values, now time.Time) (usage.Report, error) {
	b := usage.Budgets{WindowUSD: vals.Float("llm.budget.window-usd"), WeeklyUSD: vals.Float("llm.budget.weekly-usd")}
	var err error
	if b.Window, err = vals.Duration("llm.budget.window"); err != nil {
		return usage.Report{}, err
	}
	list, err := history.List(a.Layout.History(), history.Filter{Since: now.Add(-max(usage.Week, b.Window))})
	if err != nil {
		return usage.Report{}, err
	}
	var runs []usage.Run
	for _, s := range list {
		if s.Backend == "api" || s.Backend == "claude-api" {
			runs = append(runs, usage.Run{StartedAt: s.StartedAt, CostUSD: s.CostUSD})
		}
	}
	return usage.AssessBudget(runs, b, now), nil
}

package engine

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/statusline"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

const PlanUsageMaxAge = 10 * time.Minute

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

func (a *App) RecordStatusLine(in []byte, now time.Time) (mine string) {
	protocol, err := claudecode.ForStatusLine(in)
	if err != nil {
		protocol = claudecode.Protocols.Oldest()
	} else if session, weekly, err := protocol.StatusLineUsage(in); err == nil {
		_ = usage.RecordStatusLine(a.Layout.PlanUsage(), session, weekly, now)
	}
	format, err := protocol.StatusLine()
	if err != nil {
		return ""
	}
	mine, _ = statusline.Original(format, a.Layout.StatusLine())
	return mine
}

type StatusLineOutput struct {
	Installed bool   `json:"installed" desc:"Installed is whether Claude Code's status line runs the app's command."`
	Wraps     string `json:"wraps,omitempty" desc:"Wraps is the status line command of mine the app runs (empty: none)."`
}

func (a *App) SetStatusLine(install bool, command string) (StatusLineOutput, error) {
	format, err := claudecode.StatusLine(a.LLMEnv())
	if err != nil {
		return StatusLineOutput{}, err
	}
	if install {
		err = statusline.Install(format, a.Layout.StatusLine(), command+" "+statusline.Marker)
	} else {
		err = claudecode.UninstallStatusLine(a.LLMEnv())
	}
	if err != nil {
		return StatusLineOutput{}, err
	}
	out := StatusLineOutput{}
	out.Installed, _ = statusline.Installed(format)
	out.Wraps, _ = statusline.Original(format, a.Layout.StatusLine())
	return out, nil
}

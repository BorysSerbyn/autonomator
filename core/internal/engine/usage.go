package engine

import (
	"context"
	"fmt"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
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
	if !ok {
		return usage.Report{}, fmt.Errorf("no backend %q", vals.String("llm.backend"))
	}
	in := usage.Inputs{Now: now, PlanPath: a.Layout.PlanUsage(), MaxAge: PlanUsageMaxAge, LimitPercent: vals.Float("llm.usage-limit"),
		Budgets: usage.Budgets{WindowUSD: vals.Float("llm.budget.window-usd"), WeeklyUSD: vals.Float("llm.budget.weekly-usd")},
		Fetch:   b.PlanUsage,
		Runs: func(since time.Time) ([]usage.Run, error) {
			list, err := history.List(a.Layout.History(), history.Filter{Since: since})
			var runs []usage.Run
			for _, s := range list {
				if s.Backend == b.Name() {
					runs = append(runs, usage.Run{StartedAt: s.StartedAt, CostUSD: s.CostUSD})
				}
			}
			return runs, err
		}}
	if in.Budgets.Window, err = vals.Duration("llm.budget.window"); err != nil {
		return usage.Report{}, err
	}
	return b.Usage().Measure(ctx, in)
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

func (a *App) SetStatusLine(command string) (StatusLineOutput, error) {
	format, err := claudecode.StatusLine(a.LLMEnv())
	if err != nil {
		return StatusLineOutput{}, err
	}
	if command != "" {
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

func (a *App) planUsageUnread() (why string, installed, ok bool, err error) {
	b, err := a.Backend()
	if err != nil || b.Usage().Kind() != usage.KindPlan {
		return "", false, false, err
	}
	plan, err := usage.LoadPlan(a.Layout.PlanUsage())
	if err != nil || !plan.CantRead() {
		return "", false, false, err
	}
	format, err := claudecode.StatusLine(a.LLMEnv())
	if err != nil {
		return "", false, false, nil
	}
	installed, err = statusline.Installed(format)
	return plan.TryError, installed, err == nil, err
}

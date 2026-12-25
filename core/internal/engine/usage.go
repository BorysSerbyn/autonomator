package engine

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/statusline"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

const PlanUsageMaxAge = 10 * time.Minute

func (a *App) measuredUsage(ctx context.Context, now time.Time) (usage.Report, error) {
	vals := a.Settings()
	b, ok := registry.Get(vals.String("llm.backend"), a.LLMEnv())
	if !ok {
		return usage.Report{}, fmt.Errorf("no backend %q", vals.String("llm.backend"))
	}
	in := usage.Inputs{Now: now, PlanPath: a.Layout.PlanUsage(), MaxAge: PlanUsageMaxAge, LimitPercent: vals.Float("llm.usage-limit"),
		Budgets: usage.Budgets{WindowUSD: vals.Float("llm.budget.window-usd"), WeeklyUSD: vals.Float("llm.budget.weekly-usd")},
		Fetch:   b.PlanUsage,
		Runs: func(since time.Time) ([]usage.Run, error) {
			return answered[[]usage.Run](a, &spendAsked{Backend: b.Name(), Since: since})
		}}
	var err error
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
	a.tellChanged(&statusLineChanged{})
	out := StatusLineOutput{}
	out.Installed, _ = statusline.Installed(format)
	out.Wraps, _ = statusline.Original(format, a.Layout.StatusLine())
	return out, nil
}

type statusLineChanged struct{}

func (*statusLineChanged) answer(ctx context.Context, g *graph) (any, error) {
	return nil, g.run(ctx, g.backend().checker)
}

type spendAsked struct {
	Backend string
	Since   time.Time
}

func (q *spendAsked) answer(_ context.Context, g *graph) (any, error) {
	runs := []usage.Run{}
	for _, s := range g.backend().spending() {
		if s.Backend == q.Backend && !s.StartedAt.Before(q.Since) {
			runs = append(runs, s.Run)
		}
	}
	return runs, nil
}

var measureUsage = func(ctx context.Context, a *App) (usage.Report, error) { return a.measuredUsage(ctx, time.Now()) }

const usageEvery = 5 * time.Minute

func readUsage(ctx context.Context, a *App, d dispatch.Due) (ownChange[*backendNode], error) {
	vals := a.Settings()
	n, now := a.graph.backend(), time.Now()
	var planned, spent time.Time
	if info, err := os.Stat(a.Layout.PlanUsage()); err == nil {
		planned = info.ModTime()
	}
	if ss := n.spending(); len(ss) > 0 {
		spent = ss[len(ss)-1].StartedAt
	}
	readFor := fmt.Sprint(vals.String("llm.backend"), vals.Float("llm.usage-limit"), vals.Float("llm.budget.window-usd"), vals.Float("llm.budget.weekly-usd"), planned.UnixNano(), spent.UnixNano())
	if !byHand(d) && !n.usage.Load().due(now, usageEvery, readFor) {
		return nil, nil
	}
	r, err := measureUsage(ctx, a)
	if err != nil {
		return nil, err
	}
	return func(n *backendNode) (bool, error) { return restamps(&n.usage, r, readFor, now), nil }, nil
}

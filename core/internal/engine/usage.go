package engine

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/statusline"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

const PlanUsageMaxAge = 10 * time.Minute

type usageAsked struct {
	backend string
	percent float64
	budgets usage.Budgets
}

func usageAskedIn(vals settings.Values) (usageAsked, error) {
	window, err := vals.Duration("llm.budget.window")
	return usageAsked{vals.String("llm.backend"), vals.Float("llm.usage-limit"),
		usage.Budgets{Window: window, WindowUSD: vals.Float("llm.budget.window-usd"), WeeklyUSD: vals.Float("llm.budget.weekly-usd")}}, err
}

func (a *App) measuredUsage(ctx context.Context, asked usageAsked, now time.Time) (usage.Report, error) {
	b, ok := registry.Get(asked.backend, a.LLMEnv())
	if !ok {
		return usage.Report{}, fmt.Errorf("no backend %q", asked.backend)
	}
	return b.Usage().Measure(ctx, usage.Inputs{Now: now, PlanPath: a.Layout.PlanUsage(), MaxAge: PlanUsageMaxAge, LimitPercent: asked.percent, Budgets: asked.budgets,
		Fetch: b.PlanUsage,
		Runs: func(since time.Time) ([]usage.Run, error) {
			return a.graph.backend().spentOn(b.Name(), since), nil
		}})
}

func (o *CommandsOwn) RecordStatusLine(in []byte, now time.Time) (mine string) {
	protocol, err := claudecode.ForStatusLine(in)
	if err != nil {
		protocol = claudecode.Protocols.Oldest()
	} else if session, weekly, err := protocol.StatusLineUsage(in); err == nil {
		_ = usage.RecordStatusLine(o.Layout.PlanUsage(), session, weekly, now)
	}
	format, err := protocol.StatusLine()
	if err != nil {
		return ""
	}
	mine, _ = statusline.Original(format, o.Layout.StatusLine())
	return mine
}

type StatusLineOutput struct {
	Installed bool   `json:"installed" desc:"Installed is whether Claude Code's status line runs the app's command."`
	Wraps     string `json:"wraps,omitempty" desc:"Wraps is the status line command of mine the app runs (empty: none)."`
}

func (o *CommandsOwn) SetStatusLine(command string) (StatusLineOutput, error) {
	format, err := claudecode.StatusLine(o.Layout.agentCLIs())
	if err != nil {
		return StatusLineOutput{}, err
	}
	if command != "" {
		err = statusline.Install(format, o.Layout.StatusLine(), command+" "+statusline.Marker)
	} else {
		err = o.UninstallStatusLine()
	}
	if err != nil {
		return StatusLineOutput{}, err
	}
	o.tellChanged(&statusLineChanged{})
	out := StatusLineOutput{}
	out.Installed, _ = statusline.Installed(format)
	out.Wraps, _ = statusline.Original(format, o.Layout.StatusLine())
	return out, nil
}

func (o *CommandsOwn) UninstallStatusLine() error {
	return claudecode.UninstallStatusLine(o.Layout.agentCLIs())
}

type statusLineChanged struct{}

func (*statusLineChanged) answer(ctx context.Context, g *graph) (any, error) {
	return nil, g.run(ctx, g.backend().checker)
}

func (n *backendNode) spentOn(backend string, since time.Time) []usage.Run {
	runs := []usage.Run{}
	for _, s := range n.spending() {
		if s.Backend == backend && !s.StartedAt.Before(since) {
			runs = append(runs, s.Run)
		}
	}
	return runs
}

var measureUsage = func(ctx context.Context, a *App, asked usageAsked) (usage.Report, error) {
	return a.measuredUsage(ctx, asked, time.Now())
}

const usageEvery = 5 * time.Minute

func readUsage(ctx context.Context, a *App, d dispatch.Due) (ownChange[*backendNode], error) {
	asked, err := usageAskedIn(a.Settings())
	if err != nil {
		return nil, err
	}
	n, now := a.graph.backend(), time.Now()
	var planned, spent time.Time
	if info, err := os.Stat(a.Layout.PlanUsage()); err == nil {
		planned = info.ModTime()
	}
	if ss := n.spending(); len(ss) > 0 {
		spent = ss[len(ss)-1].StartedAt
	}
	readFor := fmt.Sprint(asked, planned.UnixNano(), spent.UnixNano())
	if !byHand(d) && !n.usage.Load().due(now, usageEvery, readFor) {
		return nil, nil
	}
	r, err := measureUsage(ctx, a, asked)
	if err != nil {
		return nil, err
	}
	return func(n *backendNode) (bool, error) { return restamps(&n.usage, r, readFor, now), nil }, nil
}

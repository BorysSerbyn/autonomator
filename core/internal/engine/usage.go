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

func (a *App) measuredUsage(ctx context.Context, asked usageAsked, now time.Time) (is usage.Measured, err error) {
	n := a.graph.backend()
	b, ok := registry.Get(asked.backend, a.LLMEnv())
	if !ok {
		return is, fmt.Errorf("no backend %q", asked.backend)
	}
	statusLine, err := usage.StatusLineSaw(a.Layout.StatusLineUsage())
	if err != nil {
		return is, err
	}
	return b.Usage().Measure(ctx, usage.Inputs{Now: now, Plan: n.plan(), StatusLine: statusLine, LimitsHit: n.limitsHit(),
		MaxAge: PlanUsageMaxAge, LimitPercent: asked.percent, Budgets: asked.budgets,
		Fetch: b.PlanUsage,
		Runs:  func(since time.Time) ([]usage.Run, error) { return n.spentOn(b.Name(), since), nil }})
}

func (o *CommandsOwn) RecordStatusLine(in []byte, now time.Time) (mine string) {
	protocol, err := claudecode.ForStatusLine(in)
	if err != nil {
		protocol = claudecode.Protocols.Oldest()
	} else if sees, err := protocol.StatusLineUsage(in); err == nil {
		_ = usage.RecordStatusLine(o.Layout.StatusLineUsage(), sees, now)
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
	o.asksToCheck(&backendNode{})
	out := StatusLineOutput{}
	out.Installed, _ = statusline.Installed(format)
	out.Wraps, _ = statusline.Original(format, o.Layout.StatusLine())
	return out, nil
}

func (o *CommandsOwn) UninstallStatusLine() error {
	return claudecode.UninstallStatusLine(o.Layout.agentCLIs())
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

var measureUsage = func(ctx context.Context, a *App, asked usageAsked) (usage.Measured, error) {
	return a.measuredUsage(ctx, asked, time.Now())
}

const usageEvery = 5 * time.Minute

func readUsage(ctx context.Context, a *App, j dispatch.Job) (ownChange[*backendNode], error) {
	asked, err := usageAskedIn(a.Settings())
	if err != nil {
		return nil, err
	}
	n, now := a.graph.backend(), time.Now()
	var seen, spent time.Time
	if info, err := os.Stat(a.Layout.StatusLineUsage()); err == nil {
		seen = info.ModTime()
	}
	if ss := n.spending(); len(ss) > 0 {
		spent = ss[len(ss)-1].StartedAt
	}
	readFor := fmt.Sprint(asked, seen.UnixNano(), spent.UnixNano(), n.limitsHit().Latest())
	if !byHand(j) && !n.usage.Load().due(now, usageEvery, readFor) {
		return nil, nil
	}
	is, err := measureUsage(ctx, a, asked)
	if err != nil {
		return nil, err
	}
	return func(n *backendNode) error { return n.usage.holds(stamped[measured]{measured{is, asked}, readFor, now}) }, nil
}

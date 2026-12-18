package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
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
			return answered[[]usage.Run](a, &spendAsked{Backend: b.Name(), Since: since})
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

func (n *appNode) spending() spent {
	if held := n.spent.Load(); held != nil {
		return *held
	}
	return spent{}
}

func (n *appNode) spend(s spend) {
	held := n.spending()
	n.setSpent(held.window, append(slices.Clone(held.runs), s))
}

func (n *appNode) setSpent(window time.Duration, runs []spend) {
	from := time.Now().Add(-max(window, usage.Week))
	runs = slices.DeleteFunc(runs, func(s spend) bool { return s.StartedAt.Before(from) })
	n.spent.Store(&spent{window: window, runs: runs})
}

type spendAsked struct {
	Backend string
	Since   time.Time
}

func (q *spendAsked) answer(_ context.Context, g *graph) (any, error) {
	runs := []usage.Run{}
	for _, s := range g.top().spending().runs {
		if s.Backend == q.Backend && !s.StartedAt.Before(q.Since) {
			runs = append(runs, s.Run)
		}
	}
	return runs, nil
}

type spendRead struct {
	Window time.Duration
	Spent  []spend
}

func (c *spendRead) Apply(g *graph) error {
	g.top().setSpent(c.Window, c.Spent)
	return nil
}

func (a *App) readSpend() error {
	vals, err := a.Settings()
	if err != nil {
		return err
	}
	window, err := vals.Duration("llm.budget.window")
	window = max(window, usage.Week)
	if held := a.held().top().spent.Load(); err != nil || held != nil && held.window >= window {
		return err
	}
	read, err := a.spentSince(time.Now().Add(-window))
	return errors.Join(err, a.change(&spendRead{Window: window, Spent: read}))
}

func (a *App) spentSince(since time.Time) ([]spend, error) {
	var read []spend
	err := history.Scan(a.Layout.History(), "", since, func(b history.Brief) {
		if b.CostUSD > 0 {
			read = append(read, spend{Run: usage.Run{StartedAt: b.StartedAt, CostUSD: b.CostUSD}, Backend: b.Backend})
		}
	})
	return read, err
}

var measureUsage = func(ctx context.Context, a *App) (usage.Report, error) { return a.Usage(ctx, time.Now()) }

func readUsage(ctx context.Context, a *App, n Node) error {
	r, err := measureUsage(ctx, a)
	if err != nil {
		return err
	}
	n.(*appNode).usage.Store(&r)
	return nil
}

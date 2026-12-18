package engine

import (
	"context"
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

type spend struct {
	usage.Run
	Backend string
}

func (n *appNode) spend(s spend) {
	if had := n.spent.Load(); had != nil {
		n.keepSpent(append(slices.Clone(*had), s))
	}
}

func (n *appNode) keepSpent(all []spend) {
	from := time.Now().Add(-usage.Week)
	all = slices.DeleteFunc(all, func(s spend) bool { return s.StartedAt.Before(from) })
	n.spent.Store(&all)
}

type spendAsked struct {
	Backend string
	Since   time.Time
}

func (q *spendAsked) answer(_ context.Context, g *graph) (any, error) {
	all := g.top().spent.Load()
	if all == nil {
		read, err := g.current().spentSince(q.Since)
		if err != nil {
			return nil, err
		}
		all = &read
	}
	runs := []usage.Run{}
	for _, s := range *all {
		if s.Backend == q.Backend && !s.StartedAt.Before(q.Since) {
			runs = append(runs, s.Run)
		}
	}
	return runs, nil
}

type spendRead struct{ Spent []spend }

func (c *spendRead) Apply(g *graph) error {
	g.top().keepSpent(c.Spent)
	return nil
}

func (a *App) readSpend() error {
	if a.held().top().spent.Load() != nil {
		return nil
	}
	read, err := a.spentSince(time.Now().Add(-usage.Week))
	if err != nil {
		return err
	}
	return a.change(&spendRead{Spent: read})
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

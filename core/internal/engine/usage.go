package engine

import (
	"cmp"
	"context"
	"fmt"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/statusline"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

const PlanUsageMaxAge = 10 * time.Minute

func (n *backendNode) statusLine() usage.Windows { return orNone(n.seen.Load()) }

func orNone(known *usage.Windows) (is usage.Windows) {
	if known != nil {
		is = *known
	}
	return is
}

func (a *App) measuredUsage(ctx context.Context, asked usageAsked, now time.Time) (is usage.Measured, err error) {
	n := a.graph.backend()
	b, ok := registry.Get(asked.backend, a.LLMEnv())
	if !ok {
		return is, fmt.Errorf("no backend %q", asked.backend)
	}
	return b.Usage().Measure(ctx, usage.Inputs{Now: now, Plan: n.plan(), StatusLine: n.statusLine(), LimitsHit: n.limitsHit(),
		MaxAge: PlanUsageMaxAge, LimitPercent: asked.percent, Budgets: asked.budgets,
		Fetch: b.PlanUsage,
		Runs:  func(since time.Time) ([]usage.Run, error) { return n.spentOn(b.Name(), since), nil }})
}

type statusLineSaw struct{ usage.Windows }

func (c *statusLineSaw) apply(g *graph) error {
	n := g.backend()
	return n.seen.holds(n.statusLine().OrLater(c.SeenAt(time.Now())))
}

type hitInADryRun struct{ usage.Windows }

func (c *hitInADryRun) apply(g *graph) error {
	n := g.backend()
	return n.hitUnrecorded.holds(orNone(n.hitUnrecorded.Load()).OrLater(c.Windows))
}

func (o *CommandsOwn) StatusLineSees(in []byte, carried string) (mine string, told func()) {
	told = func() {}
	protocol, err := claudecode.ForStatusLine(in)
	if err != nil {
		protocol = claudecode.Protocols.Oldest()
	} else if sees, err := protocol.StatusLineUsage(in); err == nil && sees != (usage.Windows{}) {
		told = o.tells(&statusLineSaw{sees})
	}
	format, err := protocol.StatusLine()
	switch {
	case err != nil:
		return "", told
	case carried != "":
		return format.Wrapped(carried), told
	}
	return cmp.Or(format.WrappedNow(), o.Layout.formerStatusLine(format)), told
}

type StatusLineOutput struct {
	Installed bool   `json:"installed" desc:"Installed is whether Claude Code's status line runs the app's command."`
	Wraps     string `json:"wraps,omitempty" desc:"Wraps is the status line command of mine the app runs (empty: none)."`
}

func (o *CommandsOwn) SetStatusLine(command string) (out StatusLineOutput, err error) {
	format, err := claudecode.StatusLine(llm.Env{})
	if err != nil {
		return out, err
	}
	if command == "" {
		err = o.UninstallStatusLine()
	} else if err = o.Layout.statusLineCarriesMine(); err == nil {
		if err = statusline.Install(format, command); err == nil {
			err = o.Layout.forgetFormerStatusLine()
		}
	}
	if err != nil {
		return out, err
	}
	o.asksToCheck(&backendNode{})
	out.Installed, _ = statusline.Installed(format)
	out.Wraps = format.WrappedNow()
	return out, nil
}

func (o *CommandsOwn) UninstallStatusLine() error {
	if err := o.Layout.statusLineCarriesMine(); err != nil {
		return err
	}
	return claudecode.UninstallStatusLine(llm.Env{})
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
	var spent time.Time
	if ss := n.spending(); len(ss) > 0 {
		spent = ss[len(ss)-1].StartedAt
	}
	readFor := fmt.Sprint(asked, n.statusLine().Latest().UnixNano(), spent.UnixNano(), n.limitsHit().Latest())
	if !byHand(j) && !n.usage.Load().due(now, usageEvery, readFor) {
		return nil, nil
	}
	is, err := measureUsage(ctx, a, asked)
	if err != nil {
		return nil, err
	}
	return func(n *backendNode) error { return n.usage.holds(stamped[measured]{measured{is, asked}, readFor, now}) }, nil
}

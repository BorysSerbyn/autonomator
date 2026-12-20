package engine

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

func gapsAndSpendFromHistory(a *App, _ secrets.Store) error {
	if runs, _ := os.ReadDir(a.Layout.History()); len(runs) == 0 {
		return nil
	}
	g, err := a.state()
	if err != nil {
		return leftAsIs(fmt.Errorf("the open gaps and the week's spend, read from the run history: %w", err))
	}
	now := time.Now()
	var left []error
	for _, n := range installed[*automation](g) {
		if err := a.gapsFromHistory(n, now); err != nil {
			left = append(left, leftAsIs(fmt.Errorf("%s's gaps, read from the run history: %w", n.name, err)))
		}
	}
	var spent []spend
	err = history.Scan(a.Layout.History(), "", now.Add(-usage.Week), func(b history.Summary) {
		if b.CostUSD > 0 {
			spent = append(spent, spend{Run: usage.Run{StartedAt: b.StartedAt, CostUSD: b.CostUSD}, Backend: b.Backend})
		}
	})
	if err != nil {
		left = append(left, leftAsIs(fmt.Errorf("the week's spend, read from the run history: %w", err)))
	}
	spends := g.backend().spends()
	for _, s := range spent {
		if _, err := spends.Append(s); err != nil {
			left = append(left, leftAsIs(fmt.Errorf("the week's spend, read from the run history: %w", err)))
		}
	}
	return errors.Join(append(left, g.save())...)
}

func (a *App) gapsFromHistory(n *automation, now time.Time) error {
	def := n.def.Load()
	if def == nil || def.broken != nil {
		return nil
	}
	footing := gapFooting(def.x(), def.config)
	if footing == "" {
		return nil
	}
	marks := n.marked()
	open, err := a.readGaps(def.x(), def.config, a.graph.marks(n.hook).Listening, marks, nil, now)
	if err != nil {
		return err
	}
	n.gaps.Store(&openGaps{Footing: footing, Open: open})
	marks.Backfilled = nil
	n.marks.Store(&marks)
	return nil
}

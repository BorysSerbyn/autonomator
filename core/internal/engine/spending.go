package engine

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

type spending struct {
	leafOfTheApp
	tending
	spent   value[archive.Archive[spend]]
	unspent unsaved
}

func (g *graph) spending() *spending { return known(g, &spending{}) }

func (*spending) Name() string  { return "spending" }
func (n *spending) Key() string { return n.Name() }

func spendingJudged(unspent *string, hooks hooksGo) statustree.Verdict {
	return hooks.shownIn(statustree.Verdict{Problems: slices.Concat([]problem.Problem{}, notSaved(unspent, "what runs cost can't be saved, so the budgets forget it when the daemon stops"))})
}

type spend struct {
	ID string `json:"id,omitempty"`
	usage.Run
	Backend string `json:"backend"`
}

func (s spend) Filed() (string, time.Time) { return s.ID, s.StartedAt }
func (s spend) FiledAs(id string) spend    { s.ID = id; return s }

func spentOn(e *history.Entry) *spend {
	if r := e.Result; costMoney(e) {
		return &spend{Run: usage.Run{StartedAt: e.StartedAt, CostUSD: r.CostUSD}, Backend: cmp.Or(r.Backend, e.Backend)}
	}
	return nil
}

var weekOfSpend = archive.Keep[spend]{Within: usage.Week}

func (n *spending) joined(g *graph) {
	n.tending.joined(g)
	spent, err := archive.Open(g.app.Layout.Spent(), weekOfSpend)
	if err != nil {
		logf("the week's spend can't all be read: %v", err)
	}
	n.spent.Store(spent)
	g.tells(n, "what runs cost", spent, whoeverNamesIt)
}

func (n *spending) spends() *archive.Archive[spend] { return n.spent.Load() }

func (n *spending) kept() []spend { return n.spends().Kept() }

func (n *spending) on(provider string, since time.Time) []usage.Run {
	runs := []usage.Run{}
	for _, s := range n.kept() {
		if (s.Backend == provider || s.Backend == settings.ModelAPI) && !s.StartedAt.Before(since) {
			runs = append(runs, s.Run)
		}
	}
	return runs
}

func (n *spending) uncounted() (more []spend) {
	counted := n.kept()
	count := func(e *history.Entry) {
		s := spentOn(e)
		if s != nil && time.Since(s.StartedAt) < usage.Week && !slices.ContainsFunc(counted, s.isFor) && !slices.ContainsFunc(more, s.isFor) {
			more = append(more, *s)
		}
	}
	for h := range all[*runHistory](n.g) {
		h.runs.EachKept(count)
		for _, e := range h.itsRuns() {
			count(e)
		}
	}
	return more
}

func (s spend) isFor(as spend) bool {
	return s.StartedAt.Equal(as.StartedAt) && s.CostUSD == as.CostUSD && s.Backend == as.Backend
}

func (n *spending) countsWhatRunsCost(context.Context, *App, tryAgain) (ownChange[*spending], error) {
	if len(n.uncounted()) == 0 {
		return nil, nil
	}
	return func(n *spending) error {
		for _, s := range n.uncounted() {
			_, err := n.spends().Append(s)
			n.unspent.saved("what a run cost", err)
		}
		return nil
	}, nil
}

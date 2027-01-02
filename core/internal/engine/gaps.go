package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func (c *Client) Gaps(name string, now time.Time) ([]runstatus.Gap, error) {
	return answered[[]runstatus.Gap](c, &gapsAsked{Name: name, Now: now})
}

type gapsAsked struct {
	Name       string
	Now        time.Time
	Backfill   []time.Time
	StandAlone bool
}

func (q *gapsAsked) answer(ctx context.Context, g *graph) (any, error) {
	n, err := g.automationNamed(q.Name)
	if err != nil {
		return nil, err
	}
	if wrong := n.wrongIn(n.definition.Load()); q.StandAlone && wrong != nil {
		return nil, wrong.Err()
	}
	if _, alone := n.standsAlone(); q.StandAlone && !alone {
		return nil, errSupersedes(q.Name)
	}
	n.history().looksForItsGaps(ctx)
	shown := n.gapsShown(q.Now)
	if len(q.Backfill) == 0 {
		return shown, nil
	}
	backfill, err := g.app.toBackfill(q.Name, q.Backfill)
	for _, e := range backfill {
		if !slices.ContainsFunc(shown, func(s runstatus.Gap) bool { return s.Occurrence == e.Key() }) {
			shown = append(shown, e.shown())
		}
	}
	slices.SortStableFunc(shown, func(x, y runstatus.Gap) int { return x.At.Compare(y.At) })
	return shown, err
}

func (a *App) toBackfill(hook string, at []time.Time) (gaps []openGap, err error) {
	if len(at) == 0 {
		return nil, nil
	}
	ran := map[string]runstatus.Run{}
	runs, err := a.runsOf(hook)
	if err == nil {
		err = runs.Since(slices.MinFunc(at, time.Time.Compare), func(e *history.Entry) {
			if was, ok := ran[e.Occurrence]; !ok || was.Outcome != runstatus.OutcomeSuccess {
				ran[e.Occurrence] = e.Run
			}
		})
	}
	for _, t := range at {
		gap := backfills(t)
		if gap.Last = ran[gap.Key()]; gap.Last.Outcome != runstatus.OutcomeSuccess {
			gaps = append(gaps, gap)
		}
	}
	return gaps, err
}

func errSupersedes(name string) error {
	return fmt.Errorf("%s has no gaps: each of its runs replaces the last (each-run %s)", name, settings.EachRunSupersedes)
}

func (c *Client) Dismiss(name, key string, all bool, now time.Time) ([]runstatus.Gap, error) {
	listed, err := answered[[]runstatus.Gap](c, &gapsAsked{Name: name, Now: now, StandAlone: true})
	if err != nil {
		return nil, err
	}
	var chosen []runstatus.Gap
	switch {
	case all:
		chosen = listed
	case key == "":
		return nil, errors.New("say which gap (its occurrence), or --all")
	default:
		g, ok := findGap(listed, key)
		if !ok {
			return nil, fmt.Errorf("%s has no gap at %s (%s)", name, key, gapList(listed))
		}
		chosen = []runstatus.Gap{g}
	}
	var occ []string
	for _, g := range chosen {
		occ = append(occ, g.Occurrence)
	}
	if err := c.asks(&dismissedGaps{Name: name, Occurrences: occ, At: now}); err != nil {
		return nil, err
	}
	if chosen == nil {
		chosen = []runstatus.Gap{}
	}
	return chosen, nil
}

func findGap(listed []runstatus.Gap, occurrence string) (runstatus.Gap, bool) {
	i := slices.IndexFunc(listed, func(g runstatus.Gap) bool { return g.Occurrence == occurrence })
	if i < 0 {
		return runstatus.Gap{}, false
	}
	return listed[i], true
}

func parseLocal(s string) (time.Time, bool) {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func gapList(listed []runstatus.Gap) string {
	if len(listed) == 0 {
		return "it has none"
	}
	var occ []string
	for _, g := range listed {
		occ = append(occ, g.Occurrence)
	}
	return "its gaps: " + strings.Join(occ, ", ")
}

func (c *Client) RunsPage(f history.Filter, before string) (history.RunsPage, error) {
	return answered[history.RunsPage](c, &runsPageAsked{Filter: f, Before: before})
}

type runsPageAsked struct {
	Filter history.Filter
	Before string
}

func (q *runsPageAsked) answer(_ context.Context, g *graph) (any, error) {
	page, err := history.ListPage(g.app.Layout.History(), q.Filter, q.Before, g.runsNow()...)
	dismissed := map[string]map[string]bool{}
	for i, r := range page.Runs {
		if dismissed[r.Hook] == nil {
			dismissed[r.Hook] = g.app.dismissedOf(r.Hook)
		}
		page.Runs[i].Dismissed = dismissed[r.Hook][r.Occurrence]
	}
	return page, err
}

func (c *Client) RunEntry(id string) (*history.Entry, error) {
	return answered[*history.Entry](c, &runEntryAsked{id})
}

type runEntryAsked struct{ ID string }

func (q *runEntryAsked) answer(_ context.Context, g *graph) (any, error) {
	e, err := g.app.runEntry(q.ID)
	if err != nil {
		return e, err
	}
	e.Dismissed = g.app.dismissedOf(e.Hook)[e.Occurrence]
	return e, nil
}

func (a *App) dismissedOf(name string) map[string]bool {
	dismissed := map[string]bool{}
	if n := a.graph.automation(name); n != nil {
		for _, key := range n.toldOfGaps().Dismissed {
			dismissed[key] = true
		}
	}
	return dismissed
}

type dismissedGaps struct {
	Name        string
	Occurrences []string
	At          time.Time
}

func (c *dismissedGaps) savedIn() string { return automationKey + c.Name }

func (c *dismissedGaps) asks(g *graph) ([]*askedChange, error) {
	n, err := g.automationNamed(c.Name)
	return asksOf(n, err, func(w looper.Write, n *automation) error {
		return n.told.Holds(w, n.toldOfGaps().dismissing(c.Occurrences))
	})
}

package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/gaps"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func (a *App) Gaps(name string, now time.Time) ([]runstatus.Gap, error) {
	return answered[[]runstatus.Gap](a, &gapsAsked{Name: name, Now: now})
}

type gapsAsked struct {
	Name       string
	Now        time.Time
	Backfill   []time.Time
	StandAlone bool
}

func (q *gapsAsked) answer(_ context.Context, g *graph) (any, error) {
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
	shown := n.openGaps(q.Now)
	if len(q.Backfill) == 0 {
		return shown, nil
	}
	backfill, err := g.app.backfillGaps(q.Name, q.Backfill)
	for _, e := range backfill {
		if !slices.ContainsFunc(shown, func(s runstatus.Gap) bool { return s.Occurrence == e.Occurrence }) {
			shown = append(shown, e.Gap)
		}
	}
	slices.SortStableFunc(shown, func(x, y runstatus.Gap) int { return x.At.Compare(y.At) })
	return shown, err
}

func (a *App) backfillGaps(hook string, at []time.Time) ([]gaps.Entry, error) {
	if len(at) == 0 {
		return nil, nil
	}
	runs, err := a.runsOf(hook)
	var since []history.Entry
	if err == nil {
		since, err = runs.From(slices.MinFunc(at, time.Time.Compare))
	}
	ran := map[string]runstatus.Run{}
	for _, e := range since {
		if was, ok := ran[e.Occurrence]; !ok || was.Outcome != runstatus.OutcomeSuccess {
			ran[e.Occurrence] = e.Run
		}
	}
	var out []gaps.Entry
	for _, t := range at {
		e := gaps.Missed(t, occurrence.Backfill)
		run, ok := ran[e.Occurrence]
		switch {
		case !ok:
		case run.Outcome == runstatus.OutcomeSuccess:
			continue
		default:
			e = e.Ran(run)
		}
		out = append(out, e)
	}
	return out, err
}

func errSupersedes(name string) error {
	return fmt.Errorf("%s has no gaps: each of its runs replaces the last (each-run %s)", name, settings.EachRunSupersedes)
}

func (a *App) Dismiss(name, key string, all bool, now time.Time) ([]runstatus.Gap, error) {
	listed, err := answered[[]runstatus.Gap](a, &gapsAsked{Name: name, Now: now, StandAlone: true})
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
	if err := a.change(&dismissedGaps{Name: name, Occurrences: occ, At: now}); err != nil {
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

func (a *App) RunsPage(f history.Filter, before string) (history.RunsPage, error) {
	return answered[history.RunsPage](a, &runsPageAsked{Filter: f, Before: before})
}

type runsPageAsked struct {
	Filter history.Filter
	Before string
}

func (q *runsPageAsked) answer(_ context.Context, g *graph) (any, error) {
	page, err := history.ListPage(g.app.Layout.History(), q.Filter, q.Before)
	dismissed := map[string]map[string]bool{}
	for i, r := range page.Runs {
		if dismissed[r.Hook] == nil {
			dismissed[r.Hook] = g.app.dismissedOf(r.Hook)
		}
		page.Runs[i].Dismissed = dismissed[r.Hook][r.Occurrence]
	}
	return page, err
}

func (a *App) RunEntry(id string) (*history.Entry, error) {
	return answered[*history.Entry](a, &runEntryAsked{id})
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
	log, _ := a.gapsOf(name)
	all, _ := log.All()
	dismissed := map[string]bool{}
	for _, e := range all {
		if e.Dismissed {
			dismissed[e.Occurrence] = true
		}
	}
	return dismissed
}

type gapsCameDue struct {
	Name string
	At   []time.Time
}

func (c *gapsCameDue) apply(g *graph) (effect, error) {
	n, err := g.automationNamed(c.Name)
	if err != nil {
		return effect{}, err
	}
	var errs []error
	for _, at := range c.At {
		errs = append(errs, n.gaps.Opened(gaps.Missed(at, occurrence.StoredClock)))
	}
	return changed(), errors.Join(errs...)
}

type dismissedGaps struct {
	Name        string
	Occurrences []string
	At          time.Time
}

func (c *dismissedGaps) apply(g *graph) (effect, error) {
	n, err := g.automationNamed(c.Name)
	if err != nil {
		return effect{}, err
	}
	return changed(), n.gaps.Dismiss(c.Occurrences, c.At)
}

type gapsDropped struct {
	Name string
	IDs  []string
}

func (c *gapsDropped) apply(g *graph) (effect, error) {
	n, err := g.automationNamed(c.Name)
	if err != nil {
		return effect{}, err
	}
	return changed(), n.gaps.Drop(c.IDs...)
}

package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func (a *App) Gaps(x *Automation, now time.Time) ([]runstatus.Gap, error) {
	return answered[[]runstatus.Gap](a, &gapsAsked{Name: x.Name(), Now: now})
}

type gapsAsked struct {
	Name string
	Now  time.Time
}

func (q *gapsAsked) answer(_ context.Context, g *graph) (any, error) {
	n, err := g.automationNamed(q.Name)
	if err != nil {
		return nil, err
	}
	if gaps, built := n.openGaps(q.Now); built {
		return gaps, nil
	}
	a := g.current()
	x, err := a.Runnable(q.Name)
	if err != nil {
		return nil, err
	}
	c, err := a.RunConfig(x)
	if err != nil {
		return nil, err
	}
	return a.gapsOf(x, c, nil, q.Now)
}

func (a *App) gapsOf(x *Automation, c RunConfig, backfill []time.Time, now time.Time) ([]runstatus.Gap, error) {
	name := x.Name()
	if !c.StandsAlone {
		return nil, nil
	}
	dismissed, err := history.Dismissed(a.Layout.Dismissed(name))
	if err != nil {
		return nil, err
	}
	r, on, err := clock.Listening(a.Layout.SchedulerState(), name)
	if err != nil {
		return nil, err
	}
	on = on && r.Schedule == c.Schedule
	from := now.Add(-c.CatchUpWindow)
	r.Since = maxTime(r.Since, from)
	latest, replays := x.trigger.stream().replay(r, name, now)
	if !replays {
		if !on {
			return []runstatus.Gap{}, nil
		}
		return history.Gaps(a.Layout.History(), name, r.Since, dismissed)
	}
	to := now
	for o := range latest {
		if _, stale := o.Stale(now, c.Staleness); !stale || a.runningFor(name, o.At()) {
			to = o.At().Add(-time.Nanosecond)
		}
		break
	}
	if r.Backfilled, err = history.Backfilled(a.Layout.Backfilled(name)); err != nil {
		return nil, err
	}
	r.Backfilled = append(r.Backfilled, backfill...)
	since := from
	for _, t := range r.Backfilled {
		since = minTime(since, t)
	}
	o, err := history.ReadOutcomes(a.Layout.History(), name, since, dismissed)
	if err != nil {
		return nil, err
	}
	gaps := []runstatus.Gap{}
	past, _ := x.trigger.stream().replay(r, name, to)
	for occ := range past {
		if g, open := o.Gap(occ); open {
			if gaps = append(gaps, g); len(gaps) == runstatus.MaxGaps {
				break
			}
		}
	}
	slices.Reverse(gaps)
	return gaps, nil
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func (a *App) runningFor(name string, t time.Time) bool {
	f, err := a.RunFacts()
	if err != nil {
		return false
	}
	r := f.Ran(name).LastRun
	return r != nil && r.For != nil && r.For.Equal(t) && (r.Outcome == runstatus.OutcomeRunning || r.Outcome == runstatus.OutcomeQueued)
}

func errSupersedes(name string) error {
	return fmt.Errorf("%s has no gaps: each of its runs replaces the last (each-run %s)", name, settings.EachRunSupersedes)
}

func gapBasis(x *Automation, c RunConfig) string {
	if !c.StandsAlone {
		return ""
	}
	return fmt.Sprintf("%s %s %v", c.CatchUpWindow, c.Schedule, x.trigger.stream())
}

func readRuns(_ context.Context, a *App) error {
	if err := a.readSpend(); err != nil {
		return err
	}
	all, _, err := a.Runnables()
	if err != nil {
		return err
	}
	var couldnt []error
	for _, x := range all {
		if err := a.findGaps(x, false); err != nil {
			couldnt = append(couldnt, fmt.Errorf("%s: %w", x.Name(), err))
		}
	}
	return errors.Join(couldnt...)
}

func (a *App) findGaps(x *Automation, again bool) error {
	c, err := a.RunConfig(x)
	if err != nil {
		return nil
	}
	basis := gapBasis(x, c)
	if !again && a.held().gapsBuiltOn(x.Name(), basis) {
		return nil
	}
	gaps, err := a.gapsOf(x, c, nil, time.Now())
	if err != nil {
		return err
	}
	return a.change(&foundGaps{Name: x.Name(), Basis: basis, Gaps: gaps})
}

func (a *App) Dismiss(x *Automation, occurrence string, all bool, now time.Time) ([]runstatus.Gap, error) {
	c, err := a.RunConfig(x)
	if err != nil {
		return nil, err
	}
	if !c.StandsAlone {
		return nil, errSupersedes(x.Name())
	}
	gaps, err := a.Gaps(x, now)
	if err != nil {
		return nil, err
	}
	var chosen []runstatus.Gap
	switch {
	case all:
		chosen = gaps
	case occurrence == "":
		return nil, errors.New("say which gap (its occurrence), or --all")
	default:
		g, ok := findGap(gaps, occurrence)
		if !ok {
			return nil, fmt.Errorf("%s has no gap at %s (%s)", x.Name(), occurrence, gapList(gaps))
		}
		chosen = []runstatus.Gap{g}
	}
	var occ []string
	for _, g := range chosen {
		occ = append(occ, g.Occurrence)
	}
	if err := history.Dismiss(a.Layout.Dismissed(x.Name()), occ, now, now.Add(-c.CatchUpWindow)); err != nil {
		return nil, err
	}
	if err := a.change(&dismissedGaps{Name: x.Name(), Occurrences: occ}); err != nil {
		return nil, err
	}
	if err := a.settleBackfilled(x, now); err != nil {
		return nil, err
	}
	if chosen == nil {
		chosen = []runstatus.Gap{}
	}
	return chosen, nil
}

func (a *App) settleBackfilled(x *Automation, now time.Time) error {
	path := a.Layout.Backfilled(x.Name())
	at, err := history.Backfilled(path)
	if err != nil || len(at) == 0 {
		return err
	}
	gaps, err := a.Gaps(x, now)
	if err != nil {
		return err
	}
	return history.SetBackfilled(path, slices.DeleteFunc(at, func(t time.Time) bool {
		_, open := findGap(gaps, occurrence.Key(t))
		return !open
	}))
}

func findGap(gaps []runstatus.Gap, occurrence string) (runstatus.Gap, bool) {
	i := slices.IndexFunc(gaps, func(g runstatus.Gap) bool { return g.Occurrence == occurrence })
	if i < 0 {
		return runstatus.Gap{}, false
	}
	return gaps[i], true
}

func parseLocal(s string) (time.Time, bool) {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func gapList(gaps []runstatus.Gap) string {
	if len(gaps) == 0 {
		return "it has none"
	}
	var occ []string
	for _, g := range gaps {
		occ = append(occ, g.Occurrence)
	}
	return "its gaps: " + strings.Join(occ, ", ")
}

func (a *App) RunsPage(f history.Filter, before string) (history.RunsPage, error) {
	page, err := history.ListPage(a.Layout.History(), f, before)
	dismissed := map[string]map[string]time.Time{}
	for i, r := range page.Runs {
		if _, ok := dismissed[r.Hook]; !ok {
			dismissed[r.Hook], _ = history.Dismissed(a.Layout.Dismissed(r.Hook))
		}
		_, page.Runs[i].Dismissed = dismissed[r.Hook][r.Occurrence]
	}
	return page, err
}

func (a *App) RunEntry(id string) (*history.Entry, error) {
	e, err := history.Get(a.Layout.History(), id)
	if err != nil {
		return e, err
	}
	dismissed, _ := history.Dismissed(a.Layout.Dismissed(e.Hook))
	_, e.Dismissed = dismissed[e.Occurrence]
	return e, nil
}

type foundGaps struct {
	Name  string
	Basis string
	Gaps  []runstatus.Gap
}

func (c *foundGaps) Apply(g *graph) error {
	n, err := g.automationNamed(c.Name)
	if err == nil {
		n.gaps.Store(&gapsKept{basis: c.Basis, gaps: c.Gaps})
	}
	return err
}

type dismissedGaps struct {
	Name        string
	Occurrences []string
}

func (c *dismissedGaps) Apply(g *graph) error {
	return g.changeGaps(c.Name, func(gaps []runstatus.Gap, _ RunConfig) []runstatus.Gap {
		return slices.DeleteFunc(gaps, func(gap runstatus.Gap) bool { return slices.Contains(c.Occurrences, gap.Occurrence) })
	})
}

type cameDue struct {
	Name string
	At   []time.Time
}

func (c *cameDue) Apply(g *graph) error {
	return g.changeGaps(c.Name, func(gaps []runstatus.Gap, cfg RunConfig) []runstatus.Gap {
		for _, at := range c.At {
			gaps = opened(gaps, runstatus.Gap{Occurrence: occurrence.Key(at), At: at, Origin: occurrence.StoredClock, Outcome: runstatus.OutcomeMissed, Reason: "not run"}, false)
		}
		return gaps
	})
}

func (n *automation) ended(run runstatus.Run) {
	key := run.Occurrence
	if key == "" {
		return
	}
	n.changeGaps(func(gaps []runstatus.Gap, c RunConfig) []runstatus.Gap {
		if run.Outcome == runstatus.OutcomeSuccess {
			return slices.DeleteFunc(gaps, func(g runstatus.Gap) bool { return g.Occurrence == key })
		}
		if run.Origin == occurrence.Manual {
			return gaps
		}
		at := run.StartedAt
		if run.For != nil {
			at = *run.For
		}
		return opened(gaps, runstatus.Gap{Occurrence: key, At: at, Origin: run.Origin, Outcome: run.Outcome, Reason: run.Reason, ReasonSays: run.ReasonSays, Run: run.ID},
			occurrence.CatchesUp(run.Origin))
	})
}

func opened(gaps []runstatus.Gap, gap runstatus.Gap, onlyKnown bool) []runstatus.Gap {
	gap.Health = gap.Outcome.Health()
	if i := slices.IndexFunc(gaps, func(g runstatus.Gap) bool { return g.Occurrence == gap.Occurrence }); i >= 0 {
		if gap.Outcome == runstatus.OutcomeMissed && gap.Run == "" {
			return gaps
		}
		gap.At, gap.Origin = gaps[i].At, gaps[i].Origin
		gaps[i] = gap
		return gaps
	}
	if onlyKnown {
		return gaps
	}
	i, _ := slices.BinarySearchFunc(gaps, gap, func(x, y runstatus.Gap) int {
		return cmp.Or(x.At.Compare(y.At), strings.Compare(x.Occurrence, y.Occurrence))
	})
	gaps = slices.Insert(gaps, i, gap)
	return gaps[max(0, len(gaps)-runstatus.MaxGaps):]
}

type gapsKept struct {
	basis string
	gaps  []runstatus.Gap
}

func (g *graph) gapsBuiltOn(name, basis string) bool {
	n, err := g.automationNamed(name)
	if err != nil {
		return false
	}
	kept := n.gaps.Load()
	return kept != nil && kept.basis == basis
}

func (g *graph) changeGaps(name string, change func(gaps []runstatus.Gap, c RunConfig) []runstatus.Gap) error {
	n, err := g.automationNamed(name)
	if err == nil {
		n.changeGaps(change)
	}
	return err
}

func (n *automation) changeGaps(change func(gaps []runstatus.Gap, c RunConfig) []runstatus.Gap) {
	kept, def := n.gaps.Load(), n.def.Load()
	if kept == nil || kept.basis == "" || def == nil {
		return
	}
	from := time.Now().Add(-def.config.CatchUpWindow)
	gaps := slices.DeleteFunc(slices.Clone(kept.gaps), func(g runstatus.Gap) bool { return g.At.Before(from) })
	n.gaps.Store(&gapsKept{basis: kept.basis, gaps: change(gaps, def.config)})
}

func (n *automation) openGaps(now time.Time) ([]runstatus.Gap, bool) {
	kept, def := n.gaps.Load(), n.def.Load()
	if kept == nil || def == nil || def.broken != nil || kept.basis != gapBasis(def.x, def.config) {
		return nil, false
	}
	from := now.Add(-def.config.CatchUpWindow)
	gaps := []runstatus.Gap{}
	for _, g := range kept.gaps {
		if !g.At.Before(from) {
			gaps = append(gaps, g)
		}
	}
	return gaps, true
}

type catchingUp struct {
	Name       string
	CatchingUp *runstatus.CatchingUp
}

func (c *catchingUp) Apply(g *graph) error {
	return g.ran(c.Name, func(r *runstatus.Ran) { r.CatchingUp = c.CatchingUp })
}

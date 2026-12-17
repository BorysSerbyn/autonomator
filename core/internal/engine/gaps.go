package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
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
	c, err := a.RunConfig(x)
	if err != nil {
		return nil, err
	}
	return a.gapsOf(x, c, nil, now)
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

const GapsRefresh = 5 * time.Minute

func findGaps(_ context.Context, a *App) error {
	all, _, err := a.Runnables()
	if err != nil {
		return err
	}
	var couldnt []error
	for _, x := range all {
		c, err := a.RunConfig(x)
		if err != nil {
			continue
		}
		gaps, err := a.gapsOf(x, c, nil, time.Now())
		if err == nil {
			err = a.change(&foundGaps{Name: x.Name(), Gaps: gaps})
		}
		if err != nil {
			couldnt = append(couldnt, fmt.Errorf("%s: %w", x.Name(), err))
		}
	}
	return errors.Join(couldnt...)
}

func syncGaps(a *App, x *Automation, cfg *RunConfig) {
	if x == nil {
		return
	}
	name := x.Name()
	if cfg == nil {
		c, err := a.RunConfig(x)
		if err != nil {
			return
		}
		cfg = &c
	}
	now := time.Now()
	gaps, err := a.gapsOf(x, *cfg, nil, now)
	if err == nil {
		err = a.change(&foundGaps{Name: name, Gaps: gaps})
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "warning: could not record gaps:", err)
	}
}

func (a *App) Dismiss(x *Automation, occurrence string, all bool, now time.Time) ([]runstatus.Gap, error) {
	c, err := a.RunConfig(x)
	if err != nil {
		return nil, err
	}
	if !c.StandsAlone {
		return nil, errSupersedes(x.Name())
	}
	gaps, err := a.gapsOf(x, c, nil, now)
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
	if err := a.settleBackfilled(x.Name()); err != nil {
		return nil, err
	}
	syncGaps(a, x, &c)
	if chosen == nil {
		chosen = []runstatus.Gap{}
	}
	return chosen, nil
}

func (a *App) settleBackfilled(name string) error {
	path := a.Layout.Backfilled(name)
	at, err := history.Backfilled(path)
	if err != nil || len(at) == 0 {
		return err
	}
	dismissed, err := history.Dismissed(a.Layout.Dismissed(name))
	if err != nil {
		return err
	}
	o, err := history.ReadOutcomes(a.Layout.History(), name, at[0], dismissed)
	if err != nil {
		return err
	}
	return history.SetBackfilled(path, slices.DeleteFunc(at, func(t time.Time) bool { return o.Closed[occurrence.Key(t)] }))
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
	Name string
	Gaps []runstatus.Gap
}

func (c *foundGaps) Apply(g *graph) error {
	return g.ran(c.Name, func(r *runstatus.Ran) { r.Gaps, r.OldestGap = runstatus.GapsOf(c.Gaps) })
}

type catchingUp struct {
	Name       string
	CatchingUp *runstatus.CatchingUp
}

func (c *catchingUp) Apply(g *graph) error {
	return g.ran(c.Name, func(r *runstatus.Ran) { r.CatchingUp = c.CatchingUp })
}

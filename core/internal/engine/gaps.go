package engine

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/scheduler"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

// Gaps are x's gaps now, oldest first: none when its runs supersede.
func (a *App) Gaps(x Runnable, now time.Time) ([]runstatus.Gap, error) {
	c, err := x.runConfig(a)
	if err != nil {
		return nil, err
	}
	return a.gapsOf(x.Name(), c, nil, now)
}

// gapsOf are name's gaps now, with the occurrences backfill besides its
// own backfilled ones (a backfill not made yet), the latest
// runstatus.MaxGaps. A hook's are its events recorded; a routine's are its
// schedule's slots while it was on, since it was turned on or its schedule
// set and within its window (but its latest while it may still run), and
// its backfilled occurrences.
func (a *App) gapsOf(name string, c RunConfig, backfill []time.Time, now time.Time) ([]runstatus.Gap, error) {
	if !c.StandsAlone {
		return nil, nil
	}
	dismissed, err := history.Dismissed(a.Layout.Dismissed(name))
	if err != nil {
		return nil, err
	}
	from := now.Add(-c.CatchUpWindow)
	if a.IsHook(name) {
		return history.Gaps(a.Layout.History(), name, from, dismissed)
	}
	on, scheduled, err := scheduler.LoadOn(a.Layout.SchedulerState(), name)
	if err != nil {
		return nil, err
	}
	backfilled, err := history.Backfilled(a.Layout.Backfilled(name))
	if err != nil {
		return nil, err
	}
	backfilled = append(backfilled, backfill...)
	slices.SortFunc(backfilled, time.Time.Compare)
	since := from
	if len(backfilled) > 0 && backfilled[0].Before(since) {
		since = backfilled[0]
	}
	o, err := history.ReadOutcomes(a.Layout.History(), name, since, dismissed)
	if err != nil {
		return nil, err
	}
	gaps := []runstatus.Gap{}
	add := func(t time.Time) {
		if g, open := o.Gap(history.OccurrenceAt(t), t); open {
			if gaps = append(gaps, g); len(gaps) > runstatus.MaxGaps {
				gaps = gaps[1:]
			}
		}
	}
	var latest time.Time // added once a later slot comes, or it can't run anymore
	if scheduled {
		err = on.Occurrences(from, now, func(t time.Time) bool {
			if !latest.IsZero() {
				add(latest)
			}
			for ; len(backfilled) > 0 && !backfilled[0].After(t); backfilled = backfilled[1:] {
				if !backfilled[0].Equal(t) {
					add(backfilled[0])
				}
			}
			latest = t
			return true
		})
		if err != nil {
			return nil, err
		}
	}
	if !latest.IsZero() && now.Sub(latest) > c.Staleness && !a.runningFor(name, latest) {
		add(latest)
	}
	for _, t := range backfilled {
		add(t)
	}
	return gaps, nil
}

// runningFor says whether name's run for the occurrence at t is waiting or
// running, as run status has it.
func (a *App) runningFor(name string, t time.Time) bool {
	st, err := runstatus.Load(a.Layout.RunStatus())
	if err != nil {
		return false
	}
	r := st.Entry(name).LastRun
	return r != nil && r.For != nil && r.For.Equal(t) && (r.Outcome == runstatus.OutcomeRunning || r.Outcome == runstatus.OutcomeQueued)
}

// errSupersedes is why one whose runs supersede has no gaps to act on.
func errSupersedes(name string) error {
	return fmt.Errorf("%s has no gaps: each of its runs replaces the last (each-run %s)", name, settings.EachRunSupersedes)
}

// syncGaps records a routine's or a hook's gaps in run status, as its
// history now has them. cfg is its config (nil: it's looked up, which
// loads its kind's files).
func syncGaps(a *App, name string, cfg *RunConfig) {
	if cfg == nil {
		x, err := a.FindAny(name)
		if err != nil {
			return
		}
		c, err := x.runConfig(a)
		if err != nil {
			return
		}
		cfg = &c
	}
	now := time.Now()
	gaps, err := a.gapsOf(name, *cfg, nil, now)
	if err == nil {
		err = runstatus.SetGaps(a.Layout.RunStatus(), name, gaps, now)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "warning: could not record gaps:", err)
	}
}

// Dismiss closes gaps of x without running them, as a success would: the
// one at occurrence, or (all) every one. They're kept apart from its runs
// (Layout.Dismissed). It returns the gaps dismissed.
func (a *App) Dismiss(x Runnable, occurrence string, all bool, now time.Time) ([]runstatus.Gap, error) {
	c, err := x.runConfig(a)
	if err != nil {
		return nil, err
	}
	if !c.StandsAlone {
		return nil, errSupersedes(x.Name())
	}
	gaps, err := a.gapsOf(x.Name(), c, nil, now)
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
	syncGaps(a, x.Name(), &c)
	if chosen == nil {
		chosen = []runstatus.Gap{}
	}
	return chosen, nil
}

// settleBackfilled drops name's backfilled occurrences that are closed (a
// success, or dismissed), so they stay closed once their records are
// pruned.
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
	return history.SetBackfilled(path, slices.DeleteFunc(at, func(t time.Time) bool { return o.Closed[history.OccurrenceAt(t)] }))
}

// findGap is the gap at occurrence: as written, or (a routine's) its time
// in local time, to the minute or second.
func findGap(gaps []runstatus.Gap, occurrence string) (runstatus.Gap, bool) {
	for _, g := range gaps {
		if g.Occurrence == occurrence {
			return g, true
		}
	}
	if t, ok := parseLocal(occurrence); ok {
		for _, g := range gaps {
			if g.At.Equal(t) {
				return g, true
			}
		}
	}
	return runstatus.Gap{}, false
}

// parseLocal is s as a time, in local time unless it says its zone, to the
// minute or second.
func parseLocal(s string) (time.Time, bool) {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// gapList is gaps' occurrences, for an error.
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

// RunsPage is history.ListPage's page, each run marked Dismissed when its
// occurrence is.
func (a *App) RunsPage(f history.Filter, before string) (history.RunsPage, error) {
	page, err := history.ListPage(a.Layout.History(), f, before)
	dismissed := map[string]map[string]time.Time{}
	for i, r := range page.Runs {
		if _, ok := dismissed[r.Routine]; !ok {
			dismissed[r.Routine], _ = history.Dismissed(a.Layout.Dismissed(r.Routine))
		}
		_, page.Runs[i].Dismissed = dismissed[r.Routine][r.Occurrence]
	}
	return page, err
}

// RunEntry is history.Get's run, marked Dismissed when its occurrence is.
func (a *App) RunEntry(id string) (*history.Entry, error) {
	e, err := history.Get(a.Layout.History(), id)
	if err != nil {
		return e, err
	}
	dismissed, _ := history.Dismissed(a.Layout.Dismissed(e.Routine))
	_, e.Dismissed = dismissed[e.Occurrence]
	return e, nil
}

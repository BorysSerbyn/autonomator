package engine

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/scheduler"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

// Gaps are x's gaps now, oldest first: none when its runs supersede.
func (a *App) Gaps(x *Hook, now time.Time) ([]runstatus.Gap, error) {
	c, err := x.runConfig(a)
	if err != nil {
		return nil, err
	}
	return a.gapsOf(x, c, nil, now)
}

// gapsOf are x's gaps now (c is its config), oldest first, the latest
// runstatus.MaxGaps (working them out stops there), with the occurrences
// backfill besides its own backfilled ones (a backfill not made yet). When
// its trigger's occurrences can be replayed (a schedule's), they're its
// occurrences within its window, but its latest while it may still run,
// and its backfilled ones, whenever; when they can't (a watcher's events),
// its missed runs recorded since it was on and stood alone.
func (a *App) gapsOf(x *Hook, c RunConfig, backfill []time.Time, now time.Time) ([]runstatus.Gap, error) {
	name := x.Name()
	if !c.StandsAlone {
		return nil, nil
	}
	dismissed, err := history.Dismissed(a.Layout.Dismissed(name))
	if err != nil {
		return nil, err
	}
	r, on, err := scheduler.LoadOn(a.Layout.SchedulerState(), name)
	if err != nil {
		return nil, err
	}
	from := now.Add(-c.CatchUpWindow)
	r.Since = maxTime(r.Since, from)
	latest, replays := x.trigger.Replay(r, now)
	if !replays {
		if !on {
			return []runstatus.Gap{}, nil
		}
		return history.Gaps(a.Layout.History(), name, r.Since, dismissed)
	}
	to := now
	for o := range latest {
		if _, stale := occurrence.Stale(o.At, now, c.Staleness); !stale || a.runningFor(name, o.At) {
			to = o.At.Add(-time.Nanosecond)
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
	past, _ := x.trigger.Replay(r, to)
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
// history now has them. cfg is its config (nil: it's looked up).
func syncGaps(a *App, name string, cfg *RunConfig) {
	x, err := a.FindAny(name)
	if err != nil {
		return
	}
	if cfg == nil {
		c, err := x.runConfig(a)
		if err != nil {
			return
		}
		cfg = &c
	}
	now := time.Now()
	gaps, err := a.gapsOf(x, *cfg, nil, now)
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
func (a *App) Dismiss(x *Hook, occurrence string, all bool, now time.Time) ([]runstatus.Gap, error) {
	c, err := x.runConfig(a)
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
	return history.SetBackfilled(path, slices.DeleteFunc(at, func(t time.Time) bool { return o.Closed[occurrence.Key(t)] }))
}

// findGap is the gap at occurrence, as `show` lists it.
func findGap(gaps []runstatus.Gap, occurrence string) (runstatus.Gap, bool) {
	i := slices.IndexFunc(gaps, func(g runstatus.Gap) bool { return g.Occurrence == occurrence })
	if i < 0 {
		return runstatus.Gap{}, false
	}
	return gaps[i], true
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

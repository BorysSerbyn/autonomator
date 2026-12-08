package engine

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

// Gaps are x's gaps now, oldest first: none when its runs supersede.
func (a *App) Gaps(x Runnable, now time.Time) ([]runstatus.Gap, error) {
	c, err := x.runConfig(a)
	if err != nil {
		return nil, err
	}
	return a.gapsOf(x.Name(), c, now)
}

func (a *App) gapsOf(name string, c RunConfig, now time.Time) ([]runstatus.Gap, error) {
	if !c.StandsAlone {
		return nil, nil
	}
	dismissed, err := history.Dismissed(a.Layout.Dismissed(name))
	if err != nil {
		return nil, err
	}
	return history.Gaps(a.Layout.History(), name, now.Add(-c.CatchUpWindow), dismissed)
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
	gaps, err := a.gapsOf(name, *cfg, now)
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
	gaps, err := a.gapsOf(x.Name(), c, now)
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
	syncGaps(a, x.Name(), &c)
	if chosen == nil {
		chosen = []runstatus.Gap{}
	}
	return chosen, nil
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

// RunsPage is history.ListPage's page, each run that didn't succeed marked
// Dismissed when its occurrence is.
func (a *App) RunsPage(f history.Filter, before string) (history.RunsPage, error) {
	page, err := history.ListPage(a.Layout.History(), f, before)
	dismissed := map[string]map[string]time.Time{}
	for i, r := range page.Runs {
		if _, ok := dismissed[r.Routine]; !ok {
			dismissed[r.Routine], _ = history.Dismissed(a.Layout.Dismissed(r.Routine))
		}
		_, ok := dismissed[r.Routine][r.Occurrence]
		page.Runs[i].Dismissed = ok && r.Outcome != runstatus.OutcomeSuccess
	}
	return page, err
}

// RunEntry is history.Get's run, marked Dismissed when it didn't succeed and
// its occurrence is.
func (a *App) RunEntry(id string) (*history.Entry, error) {
	e, err := history.Get(a.Layout.History(), id)
	if err != nil || e.Outcome == runstatus.OutcomeSuccess {
		return e, err
	}
	dismissed, _ := history.Dismissed(a.Layout.Dismissed(e.Routine))
	_, e.Dismissed = dismissed[e.Occurrence]
	return e, nil
}

package engine

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/gaps"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func (a *App) Gaps(x *Automation, now time.Time) ([]runstatus.Gap, error) {
	return answered[[]runstatus.Gap](a, &gapsAsked{Name: x.Name(), Now: now})
}

type gapsAsked struct {
	Name     string
	Now      time.Time
	Backfill []time.Time
}

func (q *gapsAsked) answer(_ context.Context, g *graph) (any, error) {
	n, err := g.automationNamed(q.Name)
	if err != nil {
		return nil, err
	}
	if len(q.Backfill) == 0 {
		return n.openGaps(q.Now), nil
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
	open, err := a.readGaps(x, c, n.marked(), q.Backfill, q.Now)
	if open == nil {
		return nil, err
	}
	return open.Shown(q.Now, c.CatchUpWindow, c.Staleness, n.hook.LastRun()), err
}

func (a *App) readGaps(x *Automation, c RunConfig, marks gapMarks, backfill []time.Time, now time.Time) (*gaps.Open, error) {
	name := x.Name()
	if !c.StandsAlone {
		return gaps.Since(now), nil
	}
	r, on, err := clock.Listening(a.Layout.SchedulerState(), name)
	if err != nil {
		return nil, err
	}
	since := now
	if on && r.Schedule == c.Schedule {
		since = occurrence.Later(r.Since, now.Add(-c.CatchUpWindow))
	} else {
		r = occurrence.Listening{}
	}
	r.Since = since
	r.Backfilled = append(slices.Clone(marks.Backfilled), backfill...)
	var due []occurrence.Expected
	if replayed, ok := x.trigger.stream().replay(r, name, now); ok {
		due = slices.Collect(replayed)
		slices.Reverse(due)
	}
	from := since
	for _, t := range r.Backfilled {
		from = occurrence.Earlier(from, t)
	}
	open := gaps.Since(since)
	read := history.Scan(a.Layout.History(), name, from, func(b history.Brief) {
		for ; len(due) > 0 && !due[0].At().After(b.StartedAt); due = due[1:] {
			open.Due(due[0].At(), due[0].Stored())
		}
		open.Ran(b.Run)
	})
	for _, e := range due {
		open.Due(e.At(), e.Stored())
	}
	open.Dismiss(slices.Collect(maps.Keys(marks.Dismissed)))
	return open, read
}

func errSupersedes(name string) error {
	return fmt.Errorf("%s has no gaps: each of its runs replaces the last (each-run %s)", name, settings.EachRunSupersedes)
}

func (a *App) ReadRuns() error { return readRuns(context.Background(), a.held().load(a).current()) }

func readRuns(_ context.Context, a *App) error {
	all, _, err := a.Runnables()
	if err != nil {
		return err
	}
	couldnt := []error{a.readSpend()}
	for _, x := range all {
		if err := a.findGaps(x, false, time.Now()); err != nil {
			couldnt = append(couldnt, fmt.Errorf("%s: %w", x.Name(), err))
		}
	}
	return errors.Join(couldnt...)
}

func (a *App) findGaps(x *Automation, again bool, now time.Time) error {
	c, err := a.RunConfig(x)
	if err != nil {
		return nil
	}
	n, err := a.held().automationNamed(x.Name())
	if err != nil {
		return err
	}
	footing := gapFooting(x, c)
	if held := n.gaps.Load(); !again && held != nil && held.footing == footing {
		return nil
	}
	open, read := a.readGaps(x, c, n.marked(), nil, now)
	if open == nil {
		return read
	}
	return errors.Join(read, a.change(&foundGaps{Name: x.Name(), Footing: footing, Open: open}))
}

func (a *App) Dismiss(x *Automation, key string, all bool, now time.Time) ([]runstatus.Gap, error) {
	c, err := a.RunConfig(x)
	if err != nil {
		return nil, err
	}
	if !c.StandsAlone {
		return nil, errSupersedes(x.Name())
	}
	listed, err := a.Gaps(x, now)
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
			return nil, fmt.Errorf("%s has no gap at %s (%s)", x.Name(), key, gapList(listed))
		}
		chosen = []runstatus.Gap{g}
	}
	var occ []string
	for _, g := range chosen {
		occ = append(occ, g.Occurrence)
	}
	if err := a.change(&dismissedGaps{Name: x.Name(), Occurrences: occ, At: now, Keep: now.Add(-c.CatchUpWindow)}); err != nil {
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
	page, err := history.ListPage(a.Layout.History(), f, before)
	var names []string
	for _, r := range page.Runs {
		names = append(names, r.Hook)
	}
	dismissed := a.dismissed(names)
	for i, r := range page.Runs {
		_, page.Runs[i].Dismissed = dismissed[r.Hook][r.Occurrence]
	}
	return page, err
}

func (a *App) RunEntry(id string) (*history.Entry, error) {
	e, err := history.Get(a.Layout.History(), id)
	if err != nil {
		return e, err
	}
	_, e.Dismissed = a.dismissed([]string{e.Hook})[e.Hook][e.Occurrence]
	return e, nil
}

type dismissedAsked struct{ Names []string }

func (q *dismissedAsked) answer(_ context.Context, g *graph) (any, error) {
	out := map[string]map[string]time.Time{}
	for _, name := range q.Names {
		if n, err := g.automationNamed(name); err == nil {
			out[name] = n.marked().Dismissed
		}
	}
	return out, nil
}

func (a *App) dismissed(names []string) map[string]map[string]time.Time {
	out, _ := answered[map[string]map[string]time.Time](a, &dismissedAsked{Names: slices.Compact(slices.Sorted(slices.Values(names)))})
	return out
}

type foundGaps struct {
	Name    string
	Footing string
	Open    *gaps.Open
}

func (c *foundGaps) Apply(g *graph) error {
	n, err := g.automationNamed(c.Name)
	if err == nil {
		n.holdGaps(&openGaps{footing: c.Footing, open: c.Open})
	}
	return err
}

type dismissedGaps struct {
	Name        string
	Occurrences []string
	At, Keep    time.Time
}

func (c *dismissedGaps) Apply(g *graph) error {
	n, err := g.automationNamed(c.Name)
	if err != nil {
		return err
	}
	m := n.marked()
	m.Dismissed = maps.Clone(m.Dismissed)
	if m.Dismissed == nil {
		m.Dismissed = map[string]time.Time{}
	}
	maps.DeleteFunc(m.Dismissed, func(_ string, at time.Time) bool { return at.Before(c.Keep) })
	for _, occ := range c.Occurrences {
		m.Dismissed[occ] = c.At
	}
	n.marks.Store(&m)
	n.changeGaps(func(open *gaps.Open) { open.Dismiss(c.Occurrences) })
	return nil
}

type backfilled struct {
	Name string
	At   []time.Time
}

func (c *backfilled) Apply(g *graph) error {
	n, err := g.automationNamed(c.Name)
	if err != nil {
		return err
	}
	m := n.marked()
	m.Backfilled = slices.CompactFunc(slices.SortedFunc(slices.Values(append(slices.Clone(m.Backfilled), c.At...)), time.Time.Compare), time.Time.Equal)
	n.marks.Store(&m)
	n.changeGaps(func(open *gaps.Open) {
		for _, at := range c.At {
			open.Due(at, occurrence.Backfill)
		}
	})
	return nil
}

type cameDue struct {
	Name string
	At   []time.Time
}

func (c *cameDue) Apply(g *graph) error {
	return g.changeGaps(c.Name, func(open *gaps.Open) {
		for _, at := range c.At {
			open.Due(at, occurrence.StoredClock)
		}
	})
}

func (g *graph) changeGaps(name string, change func(open *gaps.Open)) error {
	n, err := g.automationNamed(name)
	if err == nil {
		n.changeGaps(change)
	}
	return err
}

func (a *App) CatchingUp(name string, c *runstatus.CatchingUp) error {
	return a.change(&catchingUp{Name: name, CatchingUp: c})
}

type catchingUp struct {
	Name       string
	CatchingUp *runstatus.CatchingUp
}

func (c *catchingUp) Apply(g *graph) error {
	n, err := g.automationNamed(c.Name)
	if err == nil {
		n.catchingUp.Store(c.CatchingUp)
	}
	return err
}

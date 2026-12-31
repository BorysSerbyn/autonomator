package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type toldOfGaps struct {
	Dismissed  []string      `json:"dismissed,omitempty"`
	Backfilled []backfilled  `json:"backfilled,omitempty"`
	CatchUp    *askedCatchUp `json:"catchUp,omitempty"`
}

type backfilled struct {
	For   time.Time `json:"for"`
	Asked time.Time `json:"asked"`
}

type askedCatchUp struct {
	Asked time.Time `json:"asked"`
	Of    []string  `json:"of"`
}

type openGap struct {
	history.Gap
	backfilled bool
}

func backfills(at time.Time) openGap {
	return openGap{history.Gap{WhatFor: history.WhatFor{Time: &at}}, true}
}

func (g openGap) origin() string {
	switch {
	case g.backfilled:
		return occurrence.Backfill
	case g.Time != nil:
		return occurrence.StoredClock
	}
	return occurrence.OnEvent
}

func (g openGap) shown() runstatus.Gap {
	is := runstatus.Gap{Occurrence: g.Key(), At: g.At(), Origin: g.origin(), Outcome: g.Last.Outcome, Reason: g.Last.Reason, ReasonSays: g.Last.ReasonSays, Run: g.Last.ID, Health: g.Last.Outcome.Health()}
	if is.Run == "" {
		is.Reason = "not run yet"
	}
	return is
}

func (n *automation) toldOfGaps() toldOfGaps {
	if told := n.told.Load(); told != nil {
		return *told
	}
	return toldOfGaps{}
}

func (t *toldOfGaps) toCatchUp() bool { return t != nil && t.CatchUp != nil }

func (t toldOfGaps) empty() bool {
	return len(t.Dismissed) == 0 && len(t.Backfilled) == 0 && t.CatchUp == nil
}

func (t toldOfGaps) hasBackfilled(key string) bool {
	return slices.ContainsFunc(t.Backfilled, func(b backfilled) bool { return occurrence.Key(b.For) == key })
}

func (t toldOfGaps) isToCatchUpOn(key string) bool {
	return t.CatchUp != nil && slices.Contains(t.CatchUp.Of, key)
}

func (t toldOfGaps) keepsOpen(gap history.Gap) bool {
	return t.hasBackfilled(gap.Key()) || t.isToCatchUpOn(gap.Key())
}

func (t toldOfGaps) open(is history.Gaps, from time.Time) (open []openGap) {
	has := map[string]bool{}
	for _, gap := range is.Open() {
		key := gap.Key()
		if has[key] = true; !slices.Contains(t.Dismissed, key) && (!gap.At().Before(from) || t.keepsOpen(gap)) {
			open = append(open, openGap{gap, t.hasBackfilled(key)})
		}
	}
	for _, b := range t.Backfilled {
		gap := backfills(b.For)
		if last, _ := is.Retried(gap.Key()); !has[gap.Key()] && !last.Worked() {
			gap.Last = last.Last
			open = append(open, gap)
		}
	}
	slices.SortStableFunc(open, func(x, y openGap) int { return x.At().Compare(y.At()) })
	return open[max(0, len(open)-runstatus.MaxGaps):]
}

func (t toldOfGaps) catchingUp(is history.Gaps, open []openGap) *runstatus.CatchingUp {
	if t.CatchUp == nil {
		return nil
	}
	c := runstatus.CatchingUp{StartedAt: t.CatchUp.Asked}
	for _, key := range t.CatchUp.Of {
		switch last, ran := is.Retried(key); {
		case ran && last.Asked.Equal(t.CatchUp.Asked) && last.Worked():
			c.Done++
		case ran && last.Asked.Equal(t.CatchUp.Asked):
			c.Failed++
		case isOpen(open, key):
			c.Left++
		}
	}
	return &c
}

func isOpen(open []openGap, key string) bool {
	return slices.ContainsFunc(open, func(gap openGap) bool { return gap.Key() == key })
}

func (t toldOfGaps) toCatchUpOn(is history.Gaps, open []openGap) (left []openGap) {
	return slices.DeleteFunc(slices.Clone(open), func(gap openGap) bool {
		last, ran := is.Retried(gap.Key())
		return !t.isToCatchUpOn(gap.Key()) || ran && last.Asked.Equal(t.CatchUp.Asked)
	})
}

func (t toldOfGaps) dismissing(keys []string) toldOfGaps {
	of := func(key string) bool { return slices.Contains(keys, key) }
	t = t.withoutBackfilled(of)
	if t.CatchUp != nil {
		t.CatchUp = &askedCatchUp{t.CatchUp.Asked, slices.DeleteFunc(slices.Clone(t.CatchUp.Of), of)}
	}
	t.Dismissed = append(slices.DeleteFunc(slices.Clone(t.Dismissed), of), keys...)
	return t
}

func (t toldOfGaps) withoutBackfilled(those func(key string) bool) toldOfGaps {
	t.Backfilled = slices.DeleteFunc(slices.Clone(t.Backfilled), func(b backfilled) bool { return those(occurrence.Key(b.For)) })
	return t
}

func (t toldOfGaps) backfilling(times []time.Time, asked time.Time) toldOfGaps {
	for _, at := range times {
		key := occurrence.Key(at)
		t.Dismissed = slices.DeleteFunc(slices.Clone(t.Dismissed), func(d string) bool { return d == key })
		if !t.hasBackfilled(key) {
			t.Backfilled = append(slices.Clone(t.Backfilled), backfilled{at, asked})
		}
	}
	return t
}

func (t toldOfGaps) onceKnown(is history.Gaps) toldOfGaps {
	t = t.withoutBackfilled(func(key string) bool {
		last, _ := is.Retried(key)
		return last.Worked()
	})
	t.Dismissed = slices.DeleteFunc(slices.Clone(t.Dismissed), func(key string) bool {
		return !slices.ContainsFunc(is.Open(), func(gap history.Gap) bool { return gap.Key() == key })
	})
	return t
}

func (t toldOfGaps) since(from time.Time) time.Time {
	for _, b := range t.Backfilled {
		from = occurrence.Earlier(from, b.Asked)
	}
	if t.CatchUp != nil {
		from = occurrence.Earlier(from, t.CatchUp.Asked)
	}
	return from
}

func (n *automation) openGaps(now time.Time) []openGap { return n.openGapsAs(n.toldOfGaps(), now) }

func (n *automation) openGapsAs(told toldOfGaps, now time.Time) []openGap {
	c, alone := n.standsAlone()
	if !alone {
		return nil
	}
	return told.open(n.history().itsGaps(), now.Add(-c.CatchUpWindow))
}

func (n *automation) gapsShown(now time.Time) []runstatus.Gap { return shownAll(n.openGaps(now)) }

func shownAll(open []openGap) []runstatus.Gap {
	shown := make([]runstatus.Gap, 0, len(open))
	for _, gap := range open {
		shown = append(shown, gap.shown())
	}
	return shown
}

func (n *automation) catchingUp() *runstatus.CatchingUp {
	return n.toldOfGaps().catchingUp(n.history().itsGaps(), n.openGaps(time.Now()))
}

func (n *automation) toCatchUpOn() []openGap {
	return n.toldOfGaps().toCatchUpOn(n.history().itsGaps(), n.openGaps(time.Now()))
}

func (n *runHistory) itsGaps() history.Gaps {
	if is := n.gaps.Load(); is != nil {
		return *is
	}
	return history.Gaps{}
}

func (n *runHistory) knowsItsGaps() bool { return n.gapsFrom.Load() != nil }

func (n *runHistory) looksForItsGaps(ctx context.Context) {
	if n.looker != nil && !n.knowsItsGaps() {
		_ = n.g.run(ctx, n.looker)
	}
}

func (n *runHistory) lookedBackFrom(now time.Time) (from time.Time, looks bool) {
	of := n.g.automation(n.name)
	if of == nil {
		return from, false
	}
	c, alone := of.standsAlone()
	from = of.toldOfGaps().since(now.Add(-c.CatchUpWindow))
	return from, alone && (!n.knowsItsGaps() || from.Before(*n.gapsFrom.Load()))
}

func (n *runHistory) looksBackForGaps(context.Context, *App, tryAgain) (ownChange[*runHistory], error) {
	from, looks := n.lookedBackFrom(time.Now())
	if !looks {
		return nil, nil
	}
	var is history.Gaps
	read := map[string]bool{}
	reads := func(e *history.Entry) {
		if e.Ended() {
			is, read[e.ID] = is.After(e), true
		}
	}
	err := n.runs.Since(from, reads)
	return func(n *runHistory) error {
		filed, _ := n.runs.Listed()
		for _, f := range filed {
			if !f.At.Before(from) && !read[n.name+"/"+f.ID] {
				if e, err := n.runs.Get(f.ID); err == nil {
					reads(&e)
				}
			}
		}
		n.gaps.Store(&is)
		return n.gapsFrom.holds(from)
	}, err
}

func (n *automation) settlesItsGaps(context.Context, *App, tryAgain) (ownChange[*automation], error) {
	if !n.history().knowsItsGaps() || evaluating.Same(n.toldOfGaps(), n.toldNow()) && !n.isCaughtUp() {
		return nil, nil
	}
	return func(n *automation) error {
		if n.isCaughtUp() {
			return n.endsCatchUp(false)
		}
		return n.told.holds(n.toldNow())
	}, nil
}

func (n *automation) toldNow() toldOfGaps { return n.toldOfGaps().onceKnown(n.history().itsGaps()) }

func (n *automation) isCaughtUp() bool {
	c := n.catchingUp()
	return c != nil && (c.Left == 0 || n.TakenIn() && n.runnable() == nil)
}

type caughtUp struct {
	runstatus.CatchingUp
	stopped bool
	at      time.Time
}

func (n *automation) endsCatchUp(stopped bool) error {
	was := n.catchingUp()
	if was == nil {
		return nil
	}
	told := n.toldNow()
	told.CatchUp = nil
	n.told.Store(&told)
	return n.caughtUp.holds(caughtUp{*was, stopped, time.Now()})
}

func (n *automation) catchesUp() bool { return n.toldOfGaps().CatchUp != nil }

func (n *runHistory) staysOpen(gap history.Gap) bool {
	of := n.g.automation(n.name)
	return of != nil && of.toldOfGaps().keepsOpen(gap)
}

func (n *runHistory) letsGoOfGaps(from time.Time) error {
	if !n.knowsItsGaps() {
		return nil
	}
	is := n.itsGaps().Since(from, n.staysOpen)
	var errs []error
	for _, id := range is.TooLong() {
		_, filed, _ := strings.Cut(id, "/")
		e, err := n.runs.Get(filed)
		if err == nil {
			err = n.runs.Change(e.Cut())
		}
		errs = append(errs, err)
	}
	n.gaps.Store(new(is.Cut()))
	return errors.Join(errs...)
}

package engine

import (
	"slices"
	"time"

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
	Since time.Time `json:"since"`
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

func (t *toldOfGaps) anything() bool { return t != nil && !t.empty() }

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
		if tried := is.Retried(gap.Key()); !has[gap.Key()] && !tried.Worked() {
			gap.Last = tried.Last()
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
		switch last, ran := is.Retried(key).As(t.CatchUp.Asked); {
		case ran && last.Worked():
			c.Done++
		case ran:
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
		if !t.isToCatchUpOn(gap.Key()) {
			return true
		}
		_, ran := is.Retried(gap.Key()).As(t.CatchUp.Asked)
		return ran
	})
}

func (t toldOfGaps) dismissing(keys []string) toldOfGaps {
	of := func(key string) bool { return slices.Contains(keys, key) }
	t = t.withoutBackfilled(of)
	if t.CatchUp != nil {
		t.CatchUp = &askedCatchUp{t.CatchUp.Asked, t.CatchUp.Since, slices.DeleteFunc(slices.Clone(t.CatchUp.Of), of)}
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
	t = t.withoutBackfilled(func(key string) bool { return is.Retried(key).Worked() })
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
		from = occurrence.Earlier(from, t.CatchUp.Since)
	}
	return from
}

type caughtUp struct {
	runstatus.CatchingUp
	stopped bool
	at      time.Time
}

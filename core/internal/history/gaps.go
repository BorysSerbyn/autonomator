package history

import (
	"cmp"
	"maps"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Gap struct {
	WhatFor
	First string
	Last  runstatus.Run
	large bool
}

type Gaps struct {
	open    []Gap
	retried map[string]Retry
	tooLong []string
	version *version
}

type version struct{ _ byte }

type Retry struct {
	Asked  time.Time
	Began  time.Time
	Worked bool
}

func (g Gap) At() time.Time {
	if g.Time != nil {
		return g.Time.Local()
	}
	return occurrence.Of("", "", g.Events...).At()
}

func (g Gap) Kept(first *Entry) []occurrence.Observed {
	return slices.DeleteFunc(slices.Clone(first.Events), func(ev occurrence.Observed) bool { return !g.Has(ev) })
}

func (g Gaps) Same(as Gaps) bool { return g.version == as.version }

func (g Gaps) Open() []Gap { return g.open }

func (g Gaps) Retried(key string) (last Retry, was bool) {
	last, was = g.retried[key]
	return last, was
}

func (g Gaps) TooLong() []string { return g.tooLong }

func (g Gaps) Cut() Gaps {
	g.tooLong, g.version = nil, new(version)
	return g
}

func (g Gaps) After(e *Entry) Gaps {
	of := e.covers()
	switch {
	case !e.Ended() || of.IsOver():
		return g
	case e.IsDue():
		return g.opening(e, of)
	}
	return g.retrying(e, of)
}

func (g Gaps) opening(e *Entry, of WhatFor) Gaps {
	of.Events = slices.DeleteFunc(of.Events, func(ev occurrence.Observed) bool { return g.retried[ev.Key()].Worked })
	if !e.mayBeAGap() || of.IsOver() || g.retried[of.Key()].Worked {
		return g
	}
	is := Gap{WhatFor: of, First: e.ID, Last: howItWent(e), large: e.Cut().EventsNotKept > e.EventsNotKept}
	at, _ := slices.BinarySearchFunc(g.open, is.At(), func(x Gap, at time.Time) int { return cmp.Or(x.At().Compare(at), -1) })
	if at == len(g.open) {
		return g.now(append(g.open, is))
	}
	return g.now(slices.Insert(slices.Clone(g.open), at, is))
}

func (g Gaps) retrying(e *Entry, of WhatFor) Gaps {
	is := Retry{Asked: *cmp.Or(e.AskedAt, &time.Time{}), Began: e.StartedAt, Worked: e.Outcome == runstatus.OutcomeSuccess}
	retried := map[string]Retry{}
	maps.Copy(retried, g.retried)
	retried[e.Occurrence] = is
	for _, ev := range of.Events {
		retried[ev.Key()] = is
	}
	g.retried = retried
	var open []Gap
	for _, gap := range g.open {
		ran, left := gap.RanIn(e)
		if gap.WhatFor = left; !left.IsOver() {
			open = append(open, gap)
		}
		if gap.WhatFor, gap.Last = ran, howItWent(e); !ran.IsOver() && !is.Worked {
			open = append(open, gap)
		}
	}
	slices.SortStableFunc(open, func(x, y Gap) int { return x.At().Compare(y.At()) })
	return g.now(open)
}

func howItWent(e *Entry) runstatus.Run {
	return runstatus.Run{ID: e.ID, Outcome: e.Outcome, Reason: e.Reason, ReasonSays: e.ReasonSays}
}

func (g Gaps) now(open []Gap) Gaps {
	open = open[max(0, len(open)-runstatus.MaxGaps):]
	tooLong := slices.Clone(g.tooLong)
	for _, was := range g.open {
		if was.large && !slices.ContainsFunc(open, func(is Gap) bool { return is.First == was.First }) && !slices.Contains(tooLong, was.First) {
			tooLong = append(tooLong, was.First)
		}
	}
	g.open, g.tooLong, g.version = open, tooLong, new(version)
	return g
}

func (g Gaps) Since(from time.Time, stays func(Gap) bool) Gaps {
	open := slices.DeleteFunc(slices.Clone(g.open), func(gap Gap) bool { return gap.At().Before(from) && !stays(gap) })
	retried := maps.Clone(g.retried)
	maps.DeleteFunc(retried, func(_ string, r Retry) bool { return r.Began.Before(from) })
	if len(open) == len(g.open) && len(retried) == len(g.retried) {
		return g
	}
	g.retried = retried
	return g.now(open)
}

func (e *Entry) IsDue() bool {
	return e.Origin == occurrence.OnEvent || e.Origin == occurrence.StoredClock
}

func (e *Entry) covers() (of WhatFor) {
	is, _ := e.WhatFor()
	if at, err := time.Parse(time.RFC3339, e.Occurrence); err == nil && occurrence.CatchesUp(e.Origin) {
		is.Time = &at
	}
	of.Time = is.Time
	for _, name := range e.EventsNamed {
		of.Events = append(of.Events, NamedAs(name, *cmp.Or(e.For, &e.StartedAt))...)
	}
	for _, ev := range is.Events {
		of.Events = append(of.Events, occurrence.Observed{ID: ev.ID, Stream: ev.Stream, At: ev.At})
	}
	return of
}

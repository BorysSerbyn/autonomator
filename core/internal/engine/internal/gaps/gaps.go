package gaps

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Open struct {
	since   time.Time
	latest  time.Time
	dropped time.Time
	gaps    []runstatus.Gap
}

func Since(t time.Time) *Open { return &Open{since: t} }

func (o *Open) Clone() *Open {
	c := *o
	c.gaps = slices.Clone(o.gaps)
	return &c
}

func (o *Open) Due(at time.Time, origin string) {
	if origin == occurrence.StoredClock {
		o.latest = later(o.latest, at)
	}
	key := occurrence.Key(at)
	if o.index(key) >= 0 {
		return
	}
	g := runstatus.Gap{Occurrence: key, At: at, Origin: origin, Outcome: runstatus.OutcomeMissed, Reason: "not run"}
	if origin == occurrence.Backfill {
		g.Outcome, g.Reason = "", "not run yet"
	}
	o.insert(g)
}

func (o *Open) Ran(run runstatus.Run) {
	key := run.Occurrence
	if key == "" {
		return
	}
	i := o.index(key)
	switch {
	case run.Outcome == runstatus.OutcomeSuccess:
		if i >= 0 {
			o.gaps = slices.Delete(o.gaps, i, i+1)
		}
	case i >= 0:
		g := &o.gaps[i]
		g.Outcome, g.Reason, g.ReasonSays, g.Run, g.Health = run.Outcome, run.Reason, run.ReasonSays, run.ID, run.Outcome.Health()
	case run.Origin != occurrence.Manual && !occurrence.CatchesUp(run.Origin):
		at := run.StartedAt
		if run.For != nil {
			at = *run.For
		}
		o.insert(runstatus.Gap{Occurrence: key, At: at, Origin: run.Origin, Outcome: run.Outcome, Reason: run.Reason, ReasonSays: run.ReasonSays, Run: run.ID})
	}
}

func (o *Open) Dismiss(occurrences []string) {
	o.gaps = slices.DeleteFunc(o.gaps, func(g runstatus.Gap) bool { return slices.Contains(occurrences, g.Occurrence) })
}

func (o *Open) Closed(occurrence string, at time.Time) bool {
	return o.index(occurrence) < 0 && at.After(o.dropped)
}

func (o *Open) Recorded(occurrence string) bool {
	i := o.index(occurrence)
	return i >= 0 && o.gaps[i].Run != ""
}

func (o *Open) Shown(now time.Time, window, staleness time.Duration, last *runstatus.Run) []runstatus.Gap {
	from := later(o.since, now.Add(-window))
	pending := now.Sub(o.latest) <= staleness || last != nil && last.For != nil && last.For.Equal(o.latest) &&
		(last.Outcome == runstatus.OutcomeRunning || last.Outcome == runstatus.OutcomeQueued)
	shown := []runstatus.Gap{}
	for _, g := range o.gaps {
		waiting := pending && g.Origin == occurrence.StoredClock && g.Run == "" && g.At.Equal(o.latest)
		if !waiting && (g.Origin == occurrence.Backfill || !g.At.Before(from)) {
			shown = append(shown, g)
		}
	}
	return shown
}

func (o *Open) index(occurrence string) int {
	return slices.IndexFunc(o.gaps, func(g runstatus.Gap) bool { return g.Occurrence == occurrence })
}

func (o *Open) insert(g runstatus.Gap) {
	g.Health = g.Outcome.Health()
	i, _ := slices.BinarySearchFunc(o.gaps, g, func(x, y runstatus.Gap) int {
		return cmp.Or(x.At.Compare(y.At), strings.Compare(x.Occurrence, y.Occurrence))
	})
	o.gaps = slices.Insert(o.gaps, i, g)
	if over := len(o.gaps) - runstatus.MaxGaps; over > 0 {
		o.dropped = later(o.dropped, o.gaps[over-1].At)
		o.gaps = slices.Delete(o.gaps, 0, over)
	}
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

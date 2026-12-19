package gaps

import (
	"cmp"
	"encoding/json"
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

type saved struct {
	Since   time.Time       `json:"since"`
	Latest  time.Time       `json:"latest,omitzero"`
	Dropped time.Time       `json:"dropped,omitzero"`
	Gaps    []runstatus.Gap `json:"gaps,omitempty"`
}

func (o *Open) MarshalJSON() ([]byte, error) {
	return json.Marshal(saved{Since: o.since, Latest: o.latest, Dropped: o.dropped, Gaps: o.gaps})
}

func (o *Open) UnmarshalJSON(raw []byte) error {
	var s saved
	if err := json.Unmarshal(raw, &s); err != nil {
		return err
	}
	o.since, o.latest, o.dropped, o.gaps = s.Since, s.Latest, s.Dropped, s.Gaps
	return nil
}

func (o *Open) Merge(other *Open) {
	for _, g := range other.gaps {
		if o.index(g.Occurrence) < 0 {
			o.insert(g)
		}
	}
}

func (o *Open) Clone() *Open {
	c := *o
	c.gaps = slices.Clone(o.gaps)
	return &c
}

func (o *Open) Due(at time.Time, origin string) {
	if origin == occurrence.StoredClock {
		o.latest = occurrence.Later(o.latest, at)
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

func (o *Open) Shown(now time.Time, window, staleness time.Duration, last *runstatus.Run) []runstatus.Gap {
	from := occurrence.Later(o.since, now.Add(-window))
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
		o.dropped = occurrence.Later(o.dropped, o.gaps[over-1].At)
		o.gaps = slices.Delete(o.gaps, 0, over)
	}
}

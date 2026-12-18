package engine

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/gaps"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type openGaps struct {
	footing string
	open    *gaps.Open
}

func gapFooting(x *Automation, c RunConfig) string {
	if !c.StandsAlone {
		return ""
	}
	stream := ""
	if on := x.On(); on != nil {
		stream = on.Stream
	}
	return fmt.Sprintf("%s %s %s", c.CatchUpWindow, c.Schedule, stream)
}

type gapMarks struct {
	Dismissed  map[string]time.Time `json:"dismissed,omitempty"`
	Backfilled []time.Time          `json:"backfilled,omitempty"`
}

func (m gapMarks) with(o gapMarks) gapMarks {
	out := gapMarks{Dismissed: maps.Clone(o.Dismissed), Backfilled: slices.CompactFunc(slices.SortedFunc(slices.Values(slices.Concat(m.Backfilled, o.Backfilled)), time.Time.Compare), time.Time.Equal)}
	if out.Dismissed == nil && len(m.Dismissed) > 0 {
		out.Dismissed = map[string]time.Time{}
	}
	maps.Copy(out.Dismissed, m.Dismissed)
	return out
}

func (n *automation) marked() gapMarks {
	if m := n.marks.Load(); m != nil {
		return *m
	}
	return gapMarks{}
}

type gapsReading struct{ meanwhile []func(open *gaps.Open) }

func (g *graph) readingGaps(n *automation) (*gapsReading, gapMarks) {
	g.judging.Lock()
	defer g.judging.Unlock()
	r := &gapsReading{}
	n.reading = append(n.reading, r)
	return r, n.marked()
}

func (n *automation) gapsRead(r *gapsReading, held openGaps) {
	n.reading = slices.DeleteFunc(n.reading, func(o *gapsReading) bool { return o == r })
	if held.open == nil {
		return
	}
	if held.footing != "" {
		for _, change := range r.meanwhile {
			change(held.open)
		}
	}
	n.holdGaps(&held)
}

func (n *automation) changeGaps(change func(open *gaps.Open)) {
	for _, r := range n.reading {
		r.meanwhile = append(r.meanwhile, change)
	}
	held := n.gaps.Load()
	if held == nil || held.footing == "" {
		return
	}
	open := held.open.Clone()
	change(open)
	n.holdGaps(&openGaps{footing: held.footing, open: open})
}

func (n *automation) holdGaps(held *openGaps) {
	n.gaps.Store(held)
	m := n.marked()
	m.Backfilled = slices.DeleteFunc(slices.Clone(m.Backfilled), func(at time.Time) bool { return held.open.Closed(occurrence.Key(at), at) })
	n.marks.Store(&m)
}

func (n *automation) openGaps(now time.Time) []runstatus.Gap {
	held, def := n.gaps.Load(), n.def.Load()
	if held == nil || def == nil || def.broken != nil {
		return []runstatus.Gap{}
	}
	return held.open.Shown(now, def.config.CatchUpWindow, def.config.Staleness, n.hook.LastRun())
}

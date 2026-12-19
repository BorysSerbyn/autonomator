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
	Footing string     `json:"footing"`
	Open    *gaps.Open `json:"open"`
}

func gapFooting(x *Automation, c RunConfig) string {
	if !c.StandsAlone {
		return ""
	}
	stream := ""
	if on := x.On; on != nil {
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

func (n *automation) footGaps(footing string, listening *occurrence.Listening, c RunConfig, now time.Time) {
	if held := n.gaps.Load(); footing == "" || held != nil && held.Footing == footing {
		return
	}
	since := now
	if listening != nil && listening.Schedule == c.Schedule {
		since = listening.Since
	}
	n.gaps.Store(&openGaps{Footing: footing, Open: gaps.Since(since)})
}

func (n *automation) changeGaps(change func(open *gaps.Open)) {
	held := n.gaps.Load()
	if held == nil || held.Footing == "" {
		return
	}
	open := held.Open.Clone()
	change(open)
	n.gaps.Store(&openGaps{Footing: held.Footing, Open: open})
}

func (n *automation) heldGaps() *gaps.Open {
	held, def := n.gaps.Load(), n.def.Load()
	if held == nil || def == nil || def.broken != nil || held.Footing != gapFooting(def.x(), def.config) {
		return nil
	}
	return held.Open
}

func (n *automation) openGaps(now time.Time) []runstatus.Gap {
	open := n.heldGaps()
	if open == nil {
		return []runstatus.Gap{}
	}
	def := n.def.Load()
	return open.Shown(now, def.config.CatchUpWindow, def.config.Staleness, n.hook.LastRun())
}

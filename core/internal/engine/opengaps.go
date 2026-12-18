package engine

import (
	"fmt"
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
	return fmt.Sprintf("%s %s %v", c.CatchUpWindow, c.Schedule, x.trigger.stream())
}

type gapMarks struct {
	Dismissed  map[string]time.Time `json:"dismissed,omitempty"`
	Backfilled []time.Time          `json:"backfilled,omitempty"`
}

func (n *automation) marked() gapMarks {
	if m := n.marks.Load(); m != nil {
		return *m
	}
	return gapMarks{}
}

func (n *automation) changeGaps(change func(open *gaps.Open)) {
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

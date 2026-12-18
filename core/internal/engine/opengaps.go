package engine

import (
	"fmt"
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

func (n *automation) changeGaps(change func(open *gaps.Open)) {
	held := n.gaps.Load()
	if held == nil || held.footing == "" {
		return
	}
	open := held.open.Clone()
	change(open)
	n.gaps.Store(&openGaps{footing: held.footing, open: open})
}

func shownGaps(open *gaps.Open, c RunConfig, last *runstatus.Run, now time.Time) []runstatus.Gap {
	return open.Shown(now, c.CatchUpWindow, c.Staleness, last)
}

func (n *automation) openGaps(now time.Time) []runstatus.Gap {
	held, def := n.gaps.Load(), n.def.Load()
	if held == nil || def == nil || def.broken != nil {
		return []runstatus.Gap{}
	}
	return shownGaps(held.open, def.config, n.hook.LastRun(), now)
}

func (n *automation) recorded(occurrence string) bool {
	if last := n.hook.LastRun(); last != nil && last.Occurrence == occurrence && last.Outcome != runstatus.OutcomeRunning && last.Outcome != runstatus.OutcomeQueued {
		return true
	}
	held := n.gaps.Load()
	return held != nil && held.open.Recorded(occurrence)
}

func (n *automation) gapClosed(at time.Time) bool {
	held := n.gaps.Load()
	return held != nil && held.open.Closed(occurrence.Key(at), at)
}

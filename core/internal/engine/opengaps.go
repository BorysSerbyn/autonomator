package engine

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type gapsKept struct {
	basis string
	gaps  []runstatus.Gap
}

func gapBasis(x *Automation, c RunConfig) string {
	if !c.StandsAlone {
		return ""
	}
	return fmt.Sprintf("%s %s %v", c.CatchUpWindow, c.Schedule, x.trigger.stream())
}

func (n *automation) ended(run runstatus.Run) {
	key := run.Occurrence
	if key == "" {
		return
	}
	n.changeGaps(func(gaps []runstatus.Gap) []runstatus.Gap {
		if run.Outcome == runstatus.OutcomeSuccess {
			return slices.DeleteFunc(gaps, func(g runstatus.Gap) bool { return g.Occurrence == key })
		}
		if run.Origin == occurrence.Manual {
			return gaps
		}
		at := run.StartedAt
		if run.For != nil {
			at = *run.For
		}
		return opened(gaps, runstatus.Gap{Occurrence: key, At: at, Origin: run.Origin, Outcome: run.Outcome, Reason: run.Reason, ReasonSays: run.ReasonSays, Run: run.ID},
			occurrence.CatchesUp(run.Origin))
	})
}

func opened(gaps []runstatus.Gap, gap runstatus.Gap, onlyKnown bool) []runstatus.Gap {
	gap.Health = gap.Outcome.Health()
	if i := slices.IndexFunc(gaps, func(g runstatus.Gap) bool { return g.Occurrence == gap.Occurrence }); i >= 0 {
		if gap.Outcome == runstatus.OutcomeMissed && gap.Run == "" {
			return gaps
		}
		gap.At, gap.Origin = gaps[i].At, gaps[i].Origin
		gaps[i] = gap
		return gaps
	}
	if onlyKnown {
		return gaps
	}
	i, _ := slices.BinarySearchFunc(gaps, gap, func(x, y runstatus.Gap) int {
		return cmp.Or(x.At.Compare(y.At), strings.Compare(x.Occurrence, y.Occurrence))
	})
	gaps = slices.Insert(gaps, i, gap)
	return gaps[max(0, len(gaps)-runstatus.MaxGaps):]
}

func (n *automation) changeGaps(change func(gaps []runstatus.Gap) []runstatus.Gap) {
	kept, def := n.gaps.Load(), n.def.Load()
	if kept == nil || kept.basis == "" || def == nil {
		return
	}
	from := time.Now().Add(-def.config.CatchUpWindow)
	gaps := slices.DeleteFunc(slices.Clone(kept.gaps), func(g runstatus.Gap) bool { return g.At.Before(from) })
	n.gaps.Store(&gapsKept{basis: kept.basis, gaps: change(gaps)})
}

func (n *automation) openGaps(now time.Time) ([]runstatus.Gap, bool) {
	kept, def := n.gaps.Load(), n.def.Load()
	if kept == nil || def == nil || def.broken != nil || kept.basis != gapBasis(def.x, def.config) {
		return nil, false
	}
	from := now.Add(-def.config.CatchUpWindow)
	gaps := []runstatus.Gap{}
	for _, g := range kept.gaps {
		if !g.At.Before(from) {
			gaps = append(gaps, g)
		}
	}
	return gaps, true
}

package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

func (n *automation) nextToCatchUp() []dispatch.Due {
	if n.gaps.CatchingUp() == nil {
		return nil
	}
	if def := n.runnable(); def != nil {
		if n.g.needsAre(actionDependencies(def.Definition), statustree.TakenIn) != nil {
			return nil
		}
		for _, gap := range n.gaps.Taken() {
			occ, err := recall(n.g.app, def.Definition, gap)
			if err == nil {
				return []dispatch.Due{{Occurrence: occ, Staleness: dispatch.NeverStale, Parallel: !def.Config.Queued, OnlyIdle: true}}
			}
			logf("%s: %s failed: %v", n.name, gap.Occurrence, err)
			now := time.Now()
			run := taskOutcome(now, now, err)
			run.Hook, run.Origin, run.Occurrence, run.For = n.name, occurrence.CatchUp, gap.Occurrence, &gap.At
			fileRun(n.g.app, history.Entry{Run: run})
		}
	}
	if err := n.g.writer.apply(&catchUpEnded{Name: n.name}); err != nil {
		logf("%s: could not record the catch-up's end: %v", n.name, err)
	}
	return nil
}

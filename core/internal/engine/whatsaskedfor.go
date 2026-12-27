package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const (
	aRun     = "run"
	aCatchUp = "catch up"
	theAsk   = "ask"
	theGap   = "gap"
)

func asking(kind, id, hook string, at time.Time, what string, is any) occurrence.Observed {
	return occurrence.Observed{ID: id, Type: kind, At: at, Stream: whatsAskedFor, To: hook, Data: map[string]any{what: is}}
}

func catchingUpOn(gap runstatus.Gap) string {
	if gap.Origin == occurrence.Backfill {
		return occurrence.Backfill
	}
	return occurrence.CatchUp
}

func what[V any](j dispatch.Job, name string) (is V) {
	for _, ev := range j.Why.Observed() {
		if ev.Stream == whatsAskedFor {
			is, _ = ev.Data[name].(V)
		}
	}
	return is
}

const whatsAskedFor = "what's asked for"

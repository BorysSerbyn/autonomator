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
	theRun   = "for"
	theAsk   = "ask"
)

func asking(kind, id string, at time.Time, why occurrence.Actual, ask any) occurrence.Observed {
	return occurrence.Observed{ID: id, Type: kind, At: at, Stream: whatsAskedFor, To: why.Hook(), Data: map[string]any{theRun: why, theAsk: ask}}
}

func askingToCatchUp(hook string, gap runstatus.Gap) occurrence.Observed {
	origin := occurrence.CatchUp
	if gap.Origin == occurrence.Backfill {
		origin = occurrence.Backfill
	}
	why := occurrence.Of(hook, origin, occurrence.Observed{ID: gap.Occurrence, At: gap.At, Stream: whatsAskedFor})
	return asking(aCatchUp, gap.Occurrence, gap.At, why, gap)
}

func jobAsked(ev occurrence.Observed) dispatch.Job {
	why, _ := ev.Data[theRun].(occurrence.Actual)
	return dispatch.Job{Why: why, Ask: ev.Data[theAsk]}
}

const whatsAskedFor = "what's asked for"

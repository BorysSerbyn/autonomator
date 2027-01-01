package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

const whatsAskedFor = "what's asked for"

const (
	aRun   = "run"
	theRun = "for"
	theAsk = "ask"
)

var (
	aCheckOfEverything = happening{whatsAskedFor, "a check of everything"}
	aCheck             = happening{whatsAskedFor, "a check"}
	theUsage           = happening{whatsAskedFor, "its usage"}
	theModels          = happening{whatsAskedFor, "what it serves"}
	whatsLeftToSetUp   = happening{whatsAskedFor, "what's left to set up"}
)

func asking(kind, id string, at time.Time, why occurrence.Actual, ask any) occurrence.Observed {
	return occurrence.Observed{ID: id, Type: kind, At: at, Stream: whatsAskedFor, To: why.Hook(), Data: map[string]any{theRun: why, theAsk: ask}}
}

func whatsAsked(ev occurrence.Observed) (why occurrence.Actual, ask any) {
	why, _ = ev.Data[theRun].(occurrence.Actual)
	return why, ev.Data[theAsk]
}

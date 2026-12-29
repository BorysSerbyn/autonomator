package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/todo"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

const whatsAskedFor = "what's asked for"

const (
	aRun     = "run"
	whatDue  = "due"
	aCatchUp = "catch up"
	theRun   = "for"
	theAsk   = "ask"
)

func asking(kind, id string, at time.Time, why occurrence.Actual, ask any) occurrence.Observed {
	return occurrence.Observed{ID: id, Type: kind, At: at, Stream: whatsAskedFor, To: why.Hook(), Data: map[string]any{theRun: why, theAsk: ask}}
}

func askingFor(hook string, i todo.Item) occurrence.Observed {
	why, kind := i.For(hook), whatDue
	if i.CatchesUp() {
		kind = aCatchUp
	}
	return asking(kind, i.ID(), why.At(), why, i.Asked())
}

func itemAsked(j dispatch.Job) todo.Asked {
	asked, _ := j.Ask.(todo.Asked)
	return asked
}

func jobAsked(ev occurrence.Observed) dispatch.Job {
	why, _ := ev.Data[theRun].(occurrence.Actual)
	return dispatch.Job{Why: why, Ask: ev.Data[theAsk]}
}

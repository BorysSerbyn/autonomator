package engine

import (
	"context"
	"errors"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

const whatsAskedFor = "what's asked for"

const (
	aRun   = "run"
	theRun = "for"
	theAsk = "ask"
)

type request struct{ what string }

var (
	aCheck           = request{"a check"}
	itsFiles         = request{"its files"}
	theUsage         = request{"its usage"}
	theModels        = request{"what it serves"}
	whatIsOutdated   = request{"what it has read for how it was set up before"}
	whatsLeftToSetUp = request{"what's left to set up"}
)

func (r request) to[T statustree.Node](things ...T) (evs []sequencer.Event) {
	for _, n := range things {
		evs = append(evs, sequencer.Event{Stream: whatsAskedFor, Type: r.what, About: n.Key()})
	}
	return evs
}

func (r request) about(key string) fromOutside {
	return fromOutside{Stream: whatsAskedFor, Event: r.what, about: key}
}

func asking(kind, id string, at time.Time, why occurrence.Actual, ask any) occurrence.Observed {
	return occurrence.Observed{ID: id, Type: kind, At: at, Stream: whatsAskedFor, To: why.Hook(), Data: map[string]any{theRun: why, theAsk: ask}}
}

func whatsAsked(ev occurrence.Observed) (why occurrence.Actual, ask any) {
	why, _ = ev.Data[theRun].(occurrence.Actual)
	return why, ev.Data[theAsk]
}

func (g *graph) says(ctx context.Context, evs []sequencer.Event) error {
	return errors.Join(g.sequencer.Heard(ctx, false, evs...)(ctx), g.sequencer.OnceBuilt(ctx))
}

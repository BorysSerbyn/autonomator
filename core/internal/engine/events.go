package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/looper/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type request struct{ what string }

func eventsOn(stream string, evs ...occurrence.Observed) []sequencer.Event {
	each := make([]sequencer.Event, len(evs))
	for i := range evs {
		each[i] = sequencer.Event{Stream: stream, ID: evs[i].ID, Says: &evs[i]}
	}
	return each
}

func observed(ev sequencer.Event) (is occurrence.Observed) {
	switch says := ev.Says.(type) {
	case *occurrence.Observed:
		is = *says
	case request:
		is.Type = says.what
	}
	return is
}

func eachObserved(by sequencer.Fired) []occurrence.Observed {
	each := make([]occurrence.Observed, len(by.Events))
	for i, ev := range by.Events {
		each[i] = observed(ev)
	}
	return each
}

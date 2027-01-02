package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

func eventsOn(stream string, evs ...occurrence.Observed) []looper.Event {
	each := make([]looper.Event, len(evs))
	for i := range evs {
		each[i] = looper.Event{Stream: stream, ID: evs[i].ID, Says: &evs[i]}
	}
	return each
}

func observed(ev looper.Event) (is occurrence.Observed) {
	if says, came := ev.Says.(*occurrence.Observed); came {
		is = *says
	}
	return is
}

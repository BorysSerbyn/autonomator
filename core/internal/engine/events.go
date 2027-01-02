package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type request struct{ what string }

func eventsOn(stream string, evs ...occurrence.Observed) []looper.Event {
	each := make([]looper.Event, len(evs))
	for i := range evs {
		each[i] = looper.Event{Stream: stream, ID: evs[i].ID, Says: &evs[i]}
	}
	return each
}

func observed(ev looper.Event) (is occurrence.Observed) {
	switch says := ev.Says.(type) {
	case *occurrence.Observed:
		is = *says
	case request:
		is.Type = says.what
	}
	return is
}

package dispatch

import "github.com/BorysSerbyn/autonomator/core/internal/occurrence"

const (
	ByHand    = "by hand"
	ByATime   = "a time"
	ByAnEvent = "an event"
	ByNone    = "no event came"
	ByMissing = "it missed one"
	ByAGap    = "a gap"
)

func SetOffBy(why occurrence.Actual) string {
	switch evs := why.Observed(); {
	case why.Origin() == occurrence.Manual:
		return ByHand
	case why.IsATime():
		return ByATime
	case len(evs) > 0 && evs[len(evs)-1].Type == occurrence.Missed:
		return ByNone
	}
	return ByAnEvent
}

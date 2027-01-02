package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

const (
	theClock = "the clock"

	clockTicks looper.Stream[occurrence.Tick] = theClock
	eachSecond looper.Stream[time.Duration]   = "each second"

	tellingTheTime = "tell the time"
)

var (
	everySecond      = eachSecond.Only(time.Second.String(), nil)
	everyTick        = looper.Every(occurrence.TickEvery)
	everyMinute      = looper.Every(time.Minute)
	everyFiveMinutes = looper.Every(5 * time.Minute)
	everyHour        = looper.Every(time.Hour)
)

func onSchedule(when occurrence.Schedule) looper.FromOutside {
	return clockTicks.Only(string(when), func(hook string, t occurrence.Tick) bool {
		_, isDue := when.Within(hook, t)
		return isDue
	})
}

func onEventOf(stream, kind string) looper.FromOutside {
	return looper.Stream[*occurrence.Observed](stream).Only(kind, func(hook string, ev *occurrence.Observed) bool {
		return ev.Reaches(hook) && (automations.On{Stream: stream, Type: kind}).Matches(ev.Type)
	})
}

const whatsRequested looper.Stream[request] = whatsAskedFor

func (r request) about(n statustree.Node) looper.FromOutside {
	return whatsRequested.Only(r.what, func(_ string, asked request) bool { return asked == r }).About(n)
}

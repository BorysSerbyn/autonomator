package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type input interface {
	fromOutside | fromStateChange | fromSnapshot
	takes(p push) bool
	hears(hook, stream string, ev occurrence.Observed) bool
	inForce() bool
	fires() bool
	shownAs(by *runstatus.Waker)
}

type fromOutside struct {
	Stream string
	Event  string
	gate
}

type fromStateChange struct {
	part string
	of   string
	gate
	brings func() bool
}

type fromSnapshot struct {
	stream string
	gate
}

type gate struct{ while func() bool }

func (g gate) inForce() bool { return g.while == nil || g.while() }
func (g gate) fires() bool   { return g.inForce() }

func (t fromStateChange) fires() bool { return t.inForce() && (t.brings == nil || t.brings()) }

type push interface {
	events() (stream string, evs []occurrence.Observed)
}

type happened struct {
	on  string
	evs []occurrence.Observed
}

type stateChanged struct {
	parts []string
	at    time.Time
}

type snapshotTaken occurrence.Observed

func (h happened) events() (string, []occurrence.Observed) { return h.on, h.evs }

func (s stateChanged) events() (string, []occurrence.Observed) {
	evs := make([]occurrence.Observed, len(s.parts))
	for i, part := range s.parts {
		evs[i] = occurrence.Observed{ID: s.at.Format(time.RFC3339Nano) + " " + part, Type: part, At: s.at, Stream: stateChanges}
	}
	return stateChanges, evs
}

func (s snapshotTaken) events() (string, []occurrence.Observed) {
	return s.Stream, []occurrence.Observed{occurrence.Observed(s)}
}

func (fromOutside) takes(p push) bool     { _, is := p.(happened); return is }
func (fromStateChange) takes(p push) bool { _, is := p.(stateChanged); return is }
func (fromSnapshot) takes(p push) bool    { _, is := p.(snapshotTaken); return is }

const (
	theClock     = "the clock"
	stateChanges = "state changes"
)

func onStream(stream string) fromOutside { return fromOutside{Stream: stream} }

func every(d time.Duration) fromOutside {
	return fromOutside{Stream: theClock, Event: "@every " + d.String()}
}

func changeTo(n statustree.Node) fromStateChange {
	return fromStateChange{part: n.Key(), of: n.Key()}
}

func (t fromOutside) onlyWhile(on func() bool) fromOutside {
	t.while = on
	return t
}

func (t fromStateChange) onlyWhile(on func() bool) fromStateChange {
	t.while = on
	return t
}

func (t fromOutside) hears(hook, stream string, ev occurrence.Observed) bool {
	if t.Stream != stream {
		return false
	}
	if tick, ticked := occurrence.TickOf(ev); ticked && t.Stream == theClock && t.Event != "" {
		_, came := occurrence.Schedule(t.Event).Within(hook, tick)
		return came
	}
	return ev.Reaches(hook) && (automations.On{Stream: t.Stream, Type: t.Event}).Matches(ev.Type)
}

func (t fromStateChange) hears(_, _ string, ev occurrence.Observed) bool { return t.part == ev.Type }

func (t fromSnapshot) hears(_, stream string, _ occurrence.Observed) bool { return t.stream == stream }

func (t fromOutside) shownAs(by *runstatus.Waker) {
	if t.Stream == theClock {
		by.Schedule = t.Event
	} else {
		by.Stream = t.Stream
	}
}

func (t fromStateChange) shownAs(by *runstatus.Waker) { by.Thing = t.of }

func (t fromSnapshot) shownAs(by *runstatus.Waker) { by.Stream = t.stream }

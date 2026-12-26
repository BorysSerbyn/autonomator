package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type triggerKind int

const (
	theOutside triggerKind = iota
	aStateChange
	aSnapshot
)

type Trigger struct {
	Stream string
	Event  string
	of     string
	while  func() bool
	brings func() bool
}

type (
	fromOutside     Trigger
	fromStateChange Trigger
	fromSnapshot    Trigger
)

type input interface {
	fromOutside | fromStateChange | fromSnapshot
	from() triggerKind
}

func (fromOutside) from() triggerKind     { return theOutside }
func (fromStateChange) from() triggerKind { return aStateChange }
func (fromSnapshot) from() triggerKind    { return aSnapshot }

const (
	theClock     = "the clock"
	stateChanges = "state changes"
)

func onStream(stream string) fromOutside { return fromOutside{Stream: stream} }

func every(d time.Duration) fromOutside {
	return fromOutside{Stream: theClock, Event: "@every " + d.String()}
}

func changeTo(n statustree.Node) fromStateChange {
	return fromStateChange{Stream: stateChanges, Event: n.Key(), of: n.Key()}
}

func (t fromOutside) onlyWhile(on func() bool) fromOutside {
	t.while = on
	return t
}

func (t fromStateChange) onlyWhile(on func() bool) fromStateChange {
	t.while = on
	return t
}

func (t Trigger) inForce() bool { return t.while == nil || t.while() }

func (t Trigger) fires() bool { return t.inForce() && (t.brings == nil || t.brings()) }

func (t Trigger) hears(hook, stream string, ev occurrence.Observed) bool {
	if t.Stream != stream {
		return false
	}
	if tick, ticked := occurrence.TickOf(ev); ticked && stream == theClock && t.Event != "" {
		_, came := occurrence.Schedule(t.Event).Within(hook, tick)
		return came
	}
	return ev.Reaches(hook) && (automations.On{Stream: stream, Type: t.Event}).Matches(ev.Type)
}

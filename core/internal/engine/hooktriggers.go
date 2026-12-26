package engine

import (
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type triggerKind int

const (
	theOutside triggerKind = iota
	theState
	aSignal
)

type Trigger struct {
	from   triggerKind
	Stream string
	Event  string
	while  func() bool
	brings func() bool
}

type (
	fromOutside Trigger
	fromState   Trigger
	fromSignal  Trigger
)

type input interface {
	fromOutside | fromState | fromSignal
	trigger() Trigger
}

func (t fromOutside) trigger() Trigger { return Trigger(t).comingFrom(theOutside) }
func (t fromState) trigger() Trigger   { return Trigger(t).comingFrom(theState) }
func (t fromSignal) trigger() Trigger  { return Trigger(t).comingFrom(aSignal) }

func (t Trigger) comingFrom(k triggerKind) Trigger {
	t.from = k
	return t
}

const (
	theClock     = "the clock"
	stateChanges = "state changes"
)

func onStream(stream string) fromOutside { return fromOutside{Stream: stream} }

func every(d time.Duration) fromOutside {
	return fromOutside{Stream: theClock, Event: "@every " + d.String()}
}

func changeTo(n statustree.Node) fromState { return fromState{Stream: stateChanges, Event: n.Key()} }

var anAnswer = fromState{Stream: stateChanges, Event: answers}

func (t fromOutside) onlyWhile(on func() bool) fromOutside {
	t.while = on
	return t
}

func (t fromState) onlyWhile(on func() bool) fromState {
	t.while = on
	return t
}

func (t Trigger) inForce() bool { return t.while == nil || t.while() }

func (t Trigger) fires() bool { return t.inForce() && (t.brings == nil || t.brings()) }

func (t Trigger) hears(from triggerKind, stream, eventType string) bool {
	return t.from == from && t.Stream == stream && (automations.On{Stream: stream, Type: t.Event}).Matches(eventType)
}

func inForce(triggers []Trigger) bool { return slices.ContainsFunc(triggers, Trigger.inForce) }

func reachedBy(h Hook, from triggerKind, stream string, evs []occurrence.Observed) (occurrence.Actual, bool) {
	var reaching []occurrence.Observed
	for _, t := range h.Triggers() {
		if t.from != from || t.Stream != stream {
			continue
		}
		for _, ev := range evs {
			if tick, ticked := occurrence.TickOf(ev); stream == theClock && ticked {
				if due, came := occurrence.Schedule(t.Event).Within(h.Name(), tick); came && t.fires() {
					return due.Act(occurrence.OnEvent), true
				}
				continue
			}
			if ev.Reaches(h.Name()) && t.hears(from, stream, ev.Type) && t.fires() {
				reaching = append(reaching, ev)
			}
		}
	}
	return occurrence.Of(h.Name(), occurrence.OnEvent, reaching...), len(reaching) > 0
}

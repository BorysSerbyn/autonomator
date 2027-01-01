package engine

import (
	"cmp"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type input interface {
	fromOutside | fromStateChange | fromInput | fromOutput | fromWithin
	hears(hook string, ev occurrence.Observed) bool
	takesOn() func(ev occurrence.Observed) bool
	inForce() bool
	shownAs(by *runstatus.Waker)
	wants() wanted
	only() evaluating.Input[bool]
}

type fromOutside struct {
	Stream string
	Event  string
	about  string
	gate
	brings func(ev occurrence.Observed) bool
	takes  func(ev occurrence.Observed) bool
}

type fromStateChange struct {
	part   string
	of     string
	covers []fromStateChange
	gate
	brings func(part string) bool
}

type fromWithin struct {
	fromStateChange
	pipe evaluating.Heard
}

type isWithin interface{ within() fromWithin }

func (t fromStateChange) within() fromWithin { return fromWithin{fromStateChange: t} }
func (t fromOutput) within() fromWithin {
	return fromWithin{fromStateChange{gate: t.gate}, t.of}
}

type gate struct{ while evaluating.Input[bool] }

func (g gate) inForce() bool { return g.while == nil || evaluating.Now(g.while) }

func (g gate) only() evaluating.Input[bool] {
	if g.while == nil {
		return evaluating.Fixed(true)
	}
	return g.while
}

func (t fromOutside) bringing(brings func(ev occurrence.Observed) bool) fromOutside {
	t.brings = brings
	return t
}

func anyThing(brings func(part string) bool) fromStateChange {
	return fromStateChange{part: anyPart, brings: brings}
}

func (t fromOutside) wants() wanted {
	return wanted{stream: t.Stream, part: t.about, event: t.Event}
}

func (t fromStateChange) wants() wanted {
	return wanted{stream: stateChanges, part: t.part}
}

const (
	theClock       = "the clock"
	stateChanges   = "state changes"
	justSubscribed = sequencer.JustSubscribed
	anyPart        = ""
)

func onStream(stream string) fromOutside { return fromOutside{Stream: stream} }

func every(d time.Duration) fromOutside {
	return fromOutside{Stream: theClock, Event: "@every " + d.String()}
}

func changeTo(n statustree.Node) fromStateChange {
	return fromStateChange{part: n.Key(), of: n.Key()}
}

func changeToIts(n statustree.Node, value string) fromStateChange {
	return fromStateChange{part: partOf(n.Key(), value), of: n.Key()}
}

func toldByMany(what string) fromStateChange {
	return fromStateChange{part: partOf(theAppsKey, what)}
}

func (t fromOutside) onlyWhile(on evaluating.Input[bool]) fromOutside {
	t.while = on
	return t
}

func (t fromStateChange) onlyWhile(on evaluating.Input[bool]) fromStateChange {
	t.while = on
	return t
}

func (t fromOutside) hears(hook string, ev occurrence.Observed) bool {
	if t.brings != nil && !t.brings(ev) {
		return false
	}
	if tick, ticked := occurrence.TickOf(ev); ticked && t.Stream == theClock && t.Event != "" {
		_, came := occurrence.Schedule(t.Event).Within(hook, tick)
		return came
	}
	return ev.Reaches(hook) && (automations.On{Stream: t.Stream, Type: t.Event}).Matches(ev.Type)
}

func (t fromStateChange) hears(_ string, ev occurrence.Observed) bool {
	if ev.Type == justSubscribed {
		return true
	}
	if t.part != anyPart {
		return true
	}
	return slices.ContainsFunc(ev.Parts, func(p occurrence.Part) bool { return p.ToAny && t.brings(p.Name) })
}

func (t fromOutside) shownAs(by *runstatus.Waker) {
	if t.Stream == theClock {
		by.Schedule = t.Event
	} else {
		by.Stream = t.Stream
	}
}

func (t fromOutside) takesOn() func(ev occurrence.Observed) bool     { return t.takes }
func (t fromStateChange) takesOn() func(ev occurrence.Observed) bool { return nil }
func (fromInput) takesOn() func(ev occurrence.Observed) bool         { return nil }
func (fromOutput) takesOn() func(ev occurrence.Observed) bool        { return nil }

func (t fromStateChange) shownAs(by *runstatus.Waker) { by.Thing = cmp.Or(t.of, by.Thing) }

type wanted struct{ stream, part, event string }

func (w wanted) isIn(ev occurrence.Observed) bool {
	return w.stream == ev.Stream && (w.part == anyPart || ev.Names(w.part))
}

func (w wanted) topic() sequencer.Topic { return sequencer.Topic{From: w.stream, What: w.part} }

type fromInput struct {
	evaluating.Trigger
	gate
}

type fromOutput struct {
	of evaluating.Heard
	gate
}

func outputOf(of evaluating.Heard) fromOutput { return fromOutput{of: of} }

func (t fromOutput) onlyWhile(on evaluating.Input[bool]) fromOutput {
	t.while = on
	return t
}

func (t fromInput) wants() wanted {
	if t.Output != nil {
		return wanted{stream: t.Output.Name()}
	}
	return wanted{stream: stateChanges, part: t.Piece}
}

func (t fromOutput) wants() wanted {
	return wanted{stream: t.of.Name()}
}

func (t fromWithin) wants() wanted {
	if t.pipe != nil {
		return wanted{stream: t.pipe.Name()}
	}
	return t.fromStateChange.wants()
}

func (t fromWithin) hears(hook string, ev occurrence.Observed) bool {
	return t.pipe != nil || t.fromStateChange.hears(hook, ev)
}

func (fromInput) hears(string, occurrence.Observed) bool  { return true }
func (fromOutput) hears(string, occurrence.Observed) bool { return true }

func (t fromInput) shownAs(by *runstatus.Waker)  { by.Stream = t.Name() }
func (t fromOutput) shownAs(by *runstatus.Waker) { by.Stream = t.of.Name() }

func (t fromWithin) shownAs(by *runstatus.Waker) {
	if t.pipe != nil {
		by.Stream = t.pipe.Name()
		return
	}
	t.fromStateChange.shownAs(by)
}

func (g *graph) wider(by statustree.Node, what string, covers ...fromStateChange) fromStateChange {
	is := changeToIts(by, what)
	is.of, is.covers = covers[len(covers)-1].of, covers
	for _, t := range covers {
		g.alsoTells(by, t, is)
	}
	return is
}

func (g *graph) alsoTells(by statustree.Node, narrower, wider fromStateChange) {
	g.writer.wider.Covers(by, wider.part, narrower.part)
}

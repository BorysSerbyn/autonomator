package engine

import (
	"cmp"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type input interface {
	fromOutside | fromStateChange | fromInput | fromOutput | fromWithin
	topic() sequencer.Topic
	gives(hook string, ev sequencer.Event) (as sequencer.Event, lets bool)
	inForce() evaluating.Input[bool]
	shownAs(by *runstatus.Waker)
	shows() bool
	only() evaluating.Input[bool]
}

type fromOutside struct {
	Stream string
	Event  string
	about  string
	onlyIf func() bool
	gate
}

type fromStateChange struct {
	part   string
	of     string
	covers []fromStateChange
	gate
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

type gate struct{ while, from evaluating.Input[bool] }

func (g gate) inForce() evaluating.Input[bool] {
	if g.from == nil {
		return g.only()
	}
	return evaluating.Of2(g.only(), g.from, func(only, from bool) bool { return only && from })
}

func (gate) shows() bool { return true }

func (gate) gives(_ string, ev sequencer.Event) (as sequencer.Event, lets bool) {
	return ev, true
}

func (g gate) only() evaluating.Input[bool] {
	if g.while == nil {
		return evaluating.Fixed(true)
	}
	return g.while
}

func (t fromOutside) shows() bool { return t.about == "" }

func (t fromOutside) topic() sequencer.Topic { return sequencer.Topic{From: t.Stream, What: t.about} }

func (t fromStateChange) topic() sequencer.Topic {
	return sequencer.Topic{From: stateChanges, What: t.part}
}

const (
	theClock     = "the clock"
	itsTime      = "it's time"
	eachSecond   = "each second"
	stateChanges = "state changes"

	tellingTheTime = "tell the time"
)

const whoseListsMoved = "whose lists moved"

func signalOf(stream string) sequencer.Event {
	return sequencer.Event{Stream: stateChanges, About: stream}
}

func signalsOf(streams []string) []sequencer.Event {
	signals := make([]sequencer.Event, len(streams))
	for i, stream := range streams {
		signals[i] = signalOf(stream)
	}
	return signals
}

func onStream[S ~string](stream S) fromOutside { return fromOutside{Stream: string(stream)} }

func every(d time.Duration) fromOutside { return fromOutside{Stream: itsTime, Event: d.String()} }

var (
	everySecond      = fromOutside{Stream: eachSecond, Event: time.Second.String()}
	everyTick        = every(occurrence.TickEvery)
	everyMinute      = every(time.Minute)
	everyFiveMinutes = every(5 * time.Minute)
	everyHour        = every(time.Hour)
)

func changeTo(n statustree.Node) fromStateChange {
	return fromStateChange{part: n.Key(), of: n.Key()}
}

func changeToIts(n statustree.Node, value string) fromStateChange {
	return fromStateChange{part: state.PartOf(n.Key(), value), of: n.Key()}
}

func changeToWhatIts(n statustree.Node, holds interface{ Triggers() []evaluating.Trigger }) fromStateChange {
	return fromStateChange{part: holds.Triggers()[0].Piece, of: n.Key()}
}

func changeAcrossThings(what string) fromStateChange {
	return fromStateChange{part: state.PartOf(theAppsKey, what)}
}

func (t fromOutside) onlyWhile(on evaluating.Input[bool]) fromOutside {
	t.while = on
	return t
}

func (t fromOutside) notBefore(so evaluating.Input[bool]) fromOutside {
	t.from = so
	return t
}

func (t fromStateChange) onlyWhile(on evaluating.Input[bool]) fromStateChange {
	t.while = on
	return t
}

func (t fromOutside) heardOnlyIf(so func() bool) fromOutside {
	t.onlyIf = so
	return t
}

func (t fromOutside) gives(hook string, ev sequencer.Event) (as sequencer.Event, lets bool) {
	if t.Stream == itsTime {
		return sequencer.Event{Stream: t.Stream}, t.letsIn(hook, ev)
	}
	return ev, t.letsIn(hook, ev)
}

func (t fromOutside) letsIn(hook string, came sequencer.Event) bool {
	if came.Stream != t.Stream || t.about != "" && came.About != t.about || t.onlyIf != nil && !t.onlyIf() {
		return false
	}
	switch says := came.Says.(type) {
	case occurrence.Tick:
		if t.Event == "" {
			return true
		}
		_, isDue := occurrence.Schedule(t.Event).Within(hook, says)
		return isDue
	case time.Duration:
		return t.Event == says.String()
	}
	ev := observed(came)
	return ev.Reaches(hook) && (automations.On{Stream: t.Stream, Type: t.Event}).Matches(ev.Type)
}

func (t fromOutside) shownAs(by *runstatus.Waker) {
	switch t.Stream {
	case theClock:
		by.Schedule = t.Event
	case itsTime, eachSecond:
		by.Schedule = "@every " + t.Event
	default:
		by.Stream = t.Stream
	}
}

func (t fromStateChange) shownAs(by *runstatus.Waker) { by.Thing = cmp.Or(t.of, by.Thing) }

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

func (t fromInput) topic() sequencer.Topic {
	if t.Output != nil {
		return sequencer.Topic{From: t.Output.Name()}
	}
	return sequencer.Topic{From: stateChanges, What: t.Piece}
}

func (t fromOutput) topic() sequencer.Topic { return sequencer.Topic{From: t.of.Name()} }

func (t fromWithin) topic() sequencer.Topic {
	if t.pipe != nil {
		return sequencer.Topic{From: t.pipe.Name()}
	}
	return t.fromStateChange.topic()
}

func (t fromInput) shownAs(by *runstatus.Waker)  { by.Stream = t.Name() }
func (t fromOutput) shownAs(by *runstatus.Waker) { by.Stream = t.of.Name() }

func (t fromWithin) shownAs(by *runstatus.Waker) {
	if t.pipe != nil {
		by.Stream = t.pipe.Name()
		return
	}
	t.fromStateChange.shownAs(by)
}

func (t fromStateChange) shownAsOf(n statustree.Node) fromStateChange {
	t.of = n.Key()
	return t
}

func (g *graph) covers(by statustree.Node, wider fromStateChange, each ...fromStateChange) fromStateChange {
	wider.covers = each
	to := make([]string, len(each))
	for i, narrower := range each {
		to[i] = narrower.part
	}
	g.state.Listens(by, func() { g.state.Moved(wider.part) }, to...)
	return wider
}

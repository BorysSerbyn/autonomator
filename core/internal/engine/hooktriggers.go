package engine

import (
	"maps"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type input interface {
	fromOutside | fromStateChange | fromSnapshot
	hears(hook string, ev occurrence.Observed) bool
	inForce() bool
	shownAs(by *runstatus.Waker)
	wants() wanted
}

type fromOutside struct {
	Stream string
	Event  string
	gate
	brings func(ev occurrence.Observed) bool
}

type fromStateChange struct {
	part string
	of   string
	gate
	brings func(part string) bool
}

type fromSnapshot struct {
	stream string
	gate
}

type gate struct{ while func() bool }

func (g gate) inForce() bool { return g.while == nil || g.while() }

func (t fromOutside) bringing(brings func(ev occurrence.Observed) bool) fromOutside {
	t.brings = brings
	return t
}

func (t fromStateChange) bringing(brings func(part string) bool) fromStateChange {
	t.brings = brings
	return t
}

func anyThing(brings func(part string) bool) fromStateChange {
	return fromStateChange{part: anyPart, brings: brings}
}

func (t fromOutside) wants() wanted     { return wanted{stream: t.Stream, event: t.Event} }
func (t fromStateChange) wants() wanted { return wanted{stream: string(stateChanges), part: t.part} }
func (t fromSnapshot) wants() wanted    { return wanted{stream: t.stream} }

type stateStream string

const (
	theClock                   = "the clock"
	stateChanges   stateStream = "state changes"
	justSubscribed             = "just subscribed"
)

func changed(part string) occurrence.Observed {
	return occurrence.Observed{ID: part, Type: part, Stream: string(stateChanges)}
}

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
	return t.brings == nil || ev.Type == justSubscribed || t.brings(ev.Type)
}

func (fromSnapshot) hears(string, occurrence.Observed) bool { return true }

func (t fromOutside) shownAs(by *runstatus.Waker) {
	if t.Stream == theClock {
		by.Schedule = t.Event
	} else {
		by.Stream = t.Stream
	}
}

func (t fromStateChange) shownAs(by *runstatus.Waker) { by.Thing = t.of }

func (t fromSnapshot) shownAs(by *runstatus.Waker) { by.Stream = t.stream }

type trigger struct {
	wanted
	hook  Hook
	hears func(ev occurrence.Observed) bool
}

type wanted struct{ stream, part, event string }

func (t trigger) is(as trigger) bool { return t.hook == as.hook && t.wanted == as.wanted }

func (t trigger) given(ev occurrence.Observed) (j dispatch.Job, wanted bool) {
	if !t.hears(ev) {
		return j, false
	}
	return t.hook.comesDue(ev)
}

func given(ts []trigger, ev occurrence.Observed) (jobs []dispatch.Job) {
	for _, t := range ts {
		if j, wanted := t.given(ev); wanted {
			jobs = append(jobs, j)
		}
	}
	return jobs
}

const anyPart = ""

type subscribers struct {
	of map[string][]trigger
	to map[string][]trigger
}

type subscribedTo struct {
	list   ownValue[subscribers]
	keeper Hook
}

func (s *subscribedTo) hearing(part string) []trigger {
	if l := s.list.Load(); l != nil {
		return l.to[part]
	}
	return nil
}

func (s *subscribedTo) triggersOf(thing string) []trigger {
	if l := s.list.Load(); l != nil {
		return l.of[thing]
	}
	return nil
}

func (s *subscribedTo) all() (on []trigger) {
	if l := s.list.Load(); l != nil {
		for _, thing := range slices.Sorted(maps.Keys(l.of)) {
			on = append(on, l.of[thing]...)
		}
	}
	return on
}

func sameTriggers(a, b []trigger) bool { return slices.EqualFunc(a, b, trigger.is) }

func (l *subscribers) same(as *subscribers) bool {
	if as == nil || len(l.of) != len(as.of) {
		return false
	}
	for thing, on := range l.of {
		if !sameTriggers(on, as.of[thing]) {
			return false
		}
	}
	return true
}

func (l *subscribers) without(was *subscribers) (added []trigger) {
	for thing, on := range l.of {
		for _, t := range on {
			if was == nil || !slices.ContainsFunc(was.of[thing], t.is) {
				added = append(added, t)
			}
		}
	}
	return added
}

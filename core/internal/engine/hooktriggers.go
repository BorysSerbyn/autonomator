package engine

import (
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
	takes(p push) bool
	hears(hook, stream string, ev occurrence.Observed) bool
	inForce() bool
	fires(ev occurrence.Observed) bool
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

func (g gate) inForce() bool                  { return g.while == nil || g.while() }
func (g gate) fires(occurrence.Observed) bool { return g.inForce() }

func (t fromStateChange) fires(ev occurrence.Observed) bool {
	return t.inForce() && (t.brings == nil || ev.Type == justSubscribed || t.brings(ev.Type))
}

func (t fromOutside) fires(ev occurrence.Observed) bool {
	return t.inForce() && (t.brings == nil || t.brings(ev))
}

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
func (t fromStateChange) wants() wanted { return wanted{stream: stateChanges, part: t.part} }
func (t fromSnapshot) wants() wanted    { return wanted{stream: t.stream} }

type push interface {
	reaching(heard func(stream string, ev occurrence.Observed) bool) []occurrence.Observed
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

func (h happened) reaching(heard func(stream string, ev occurrence.Observed) bool) (evs []occurrence.Observed) {
	for _, ev := range h.evs {
		if heard(h.on, ev) {
			evs = append(evs, ev)
		}
	}
	return evs
}

func (s stateChanged) reaching(heard func(stream string, ev occurrence.Observed) bool) (evs []occurrence.Observed) {
	for _, part := range s.parts {
		if ev := (occurrence.Observed{Type: part, At: s.at, Stream: stateChanges}); heard(stateChanges, ev) {
			ev.ID = s.at.Format(time.RFC3339Nano) + " " + part
			evs = append(evs, ev)
		}
	}
	return evs
}

func (s snapshotTaken) reaching(heard func(stream string, ev occurrence.Observed) bool) []occurrence.Observed {
	return happened{s.Stream, []occurrence.Observed{occurrence.Observed(s)}}.reaching(heard)
}

func (fromOutside) takes(p push) bool     { _, is := p.(happened); return is }
func (fromStateChange) takes(p push) bool { _, is := p.(stateChanged); return is }
func (fromSnapshot) takes(p push) bool    { _, is := p.(snapshotTaken); return is }

const (
	theClock       = "the clock"
	stateChanges   = "state changes"
	justSubscribed = "just subscribed"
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

func (t fromStateChange) hears(_, _ string, ev occurrence.Observed) bool {
	return t.part == ev.Type || t.part == anyPart || ev.Type == justSubscribed
}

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

type trigger struct {
	wanted
	hook  Hook
	hears func(p push) []occurrence.Observed
}

type wanted struct{ stream, part, event string }

func (t trigger) is(as trigger) bool { return t.hook == as.hook && t.wanted == as.wanted }

func (t trigger) hear(p push, list *triggered) {
	if evs := t.hears(p); len(evs) > 0 {
		list.put(t.hook, evs)
	}
}

type triggered struct {
	hooks []Hook
	evs   map[Hook][]occurrence.Observed
}

func (l *triggered) put(h Hook, evs []occurrence.Observed) {
	if l.evs == nil {
		l.evs = map[Hook][]occurrence.Observed{}
	}
	if _, already := l.evs[h]; !already {
		l.hooks = append(l.hooks, h)
	}
	for _, ev := range evs {
		if !slices.ContainsFunc(l.evs[h], func(o occurrence.Observed) bool { return o.Stream == ev.Stream && o.ID == ev.ID }) {
			l.evs[h] = append(l.evs[h], ev)
		}
	}
}

func (l *triggered) jobs() (jobs []dispatch.Job) {
	for _, h := range l.hooks {
		for _, why := range h.comesDue(l.evs[h]) {
			jobs = append(jobs, dispatch.Job{Why: why})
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

func (s *subscribedTo) push(p push, list *triggered, parts ...string) {
	for _, part := range parts {
		for _, t := range s.hearing(part) {
			t.hear(p, list)
		}
	}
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

const whatsAskedFor = "what's asked for"

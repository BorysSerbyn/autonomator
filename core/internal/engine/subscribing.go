package engine

import (
	"context"
	"slices"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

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

func (l *triggered) due(busy func(hook string) bool) (dues []dispatch.Due) {
	for _, h := range l.hooks {
		dues = append(dues, h.due(l.evs[h], busy(h.Name()))...)
	}
	return dues
}

const anyPart = ""

type subscribers struct {
	of map[string][]trigger
	to map[string][]trigger
}

type subscribedTo struct {
	stream string
	list   atomic.Pointer[subscribers]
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

func triggersOf(n statustree.Node) (all []trigger) {
	if x, is := n.(*automation); is {
		all = x.automator.on()
	}
	if of, tended := n.(thing); tended {
		for _, h := range of.tendedBy().hooks {
			all = append(all, h.on()...)
		}
	}
	return all
}

func triggersOn(n statustree.Node, stream string) []trigger {
	return slices.DeleteFunc(triggersOf(n), func(t trigger) bool { return t.stream != stream })
}

func sameTriggers(a, b []trigger) bool { return slices.EqualFunc(a, b, trigger.is) }

func (g *graph) subscribersOf(stream string) *subscribers {
	l := &subscribers{of: map[string][]trigger{}, to: map[string][]trigger{}}
	for _, n := range g.exists.All() {
		if on := triggersOn(n, stream); len(on) > 0 {
			l.of[n.Key()] = on
			for _, t := range on {
				l.to[t.part] = append(l.to[t.part], t)
			}
		}
	}
	return l
}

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

func (g *graph) keepsSubscribers[T thing](of T, name string, called deed, s *subscribedTo) {
	s.stream = name
	s.keeper = g.controller(of, called, func(context.Context, *App, tryAgain) (ownChange[T], error) {
		return func(T) (bool, error) {
			is := g.subscribersOf(name)
			if is.same(s.list.Load()) {
				return false, nil
			}
			s.list.Store(is)
			return true, nil
		}, nil
	}, anyThing(func(part string) bool {
		var wants []trigger
		if n := g.exists.At(part); n != nil {
			wants = triggersOn(n, name)
		}
		return !sameTriggers(wants, s.triggersOf(part))
	}))
}

func (g *graph) subscribedTo(stream string) *subscribedTo {
	switch stream {
	case stateChanges:
		return &g.theApp().told
	case string(theStatus):
		return &known(g, &appStream{name: string(theStatus)}).told
	}
	_, read := g.streamCalled(stream)
	return &read.subscribedTo
}

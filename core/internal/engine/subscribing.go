package engine

import (
	"context"
	"maps"
	"slices"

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

func (s *subscribedTo) listeners(g *graph) (out []statustree.Node) {
	if l := s.list.Load(); l != nil {
		for _, key := range slices.Sorted(maps.Keys(l.of)) {
			if n := g.exists.At(key); n != nil {
				out = append(out, n)
			}
		}
	}
	return out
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

func (g *graph) keepsSubscribers[T thing](of T, name string, called deed, to func(T) *subscribedTo) {
	to(of).keeper = g.controller(of, called, func(context.Context, *App, tryAgain) (ownChange[T], error) {
		return func(of T) error {
			if is := g.subscribersOf(name); !is.same(to(of).list.Load()) {
				to(of).list.Store(is)
			}
			return nil
		}, nil
	}, anyThing(func(part string) bool {
		var wants []trigger
		if n := g.exists.At(part); n != nil {
			wants = triggersOn(n, name)
		}
		return !sameTriggers(wants, to(of).triggersOf(part))
	}))
}

func (g *graph) subscribedTo(stream string) *subscribedTo {
	switch stream {
	case stateChanges:
		return &g.theApp().told
	case string(theStatus), whatsAskedFor:
		if n := known(g, &appStream{name: stream}); n != nil {
			return &n.told
		}
		return &subscribedTo{}
	}
	_, read := g.streamCalled(stream)
	return &read.subscribedTo
}

func (g *graph) heard(ctx context.Context, stream string, evs ...occurrence.Observed) (jobs int) {
	to := g.subscribedTo(stream)
	for _, keeper := range []Hook{g.theApp().told.keeper, to.keeper} {
		if keeper != nil && g.disp.OnceIdle(ctx, keeper.Name()) != nil {
			return 0
		}
	}
	return g.push(to, happened{stream, evs})
}

func (g *graph) push(to *subscribedTo, is push) int {
	var list triggered
	to.push(is, &list, anyPart)
	jobs := list.jobs()
	g.disp.Take(jobs...)
	return len(jobs)
}

func (g *graph) pushed(is snapshotTaken) { g.push(g.subscribedTo(string(theStatus)), is) }

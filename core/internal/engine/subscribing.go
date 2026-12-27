package engine

import (
	"context"
	"maps"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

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

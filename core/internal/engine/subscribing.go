package engine

import (
	"context"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/mainloop"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func (s *subscribedTo) listeners() (out []statustree.Node) {
	if l := s.list.Load(); l != nil {
		for n := range l.of {
			out = append(out, n)
		}
	}
	slices.SortFunc(out, func(a, b statustree.Node) int { return strings.Compare(a.Key(), b.Key()) })
	return out
}

func (s *subscribedTo) hasLost(g *graph) bool {
	if l := s.list.Load(); l != nil {
		for n := range l.of {
			if g.exists.At(n.Key()) != n {
				return true
			}
		}
	}
	return false
}

func (g *graph) triggersOn(of thing, stream string) (on []*trigger) {
	stillBuilding := stream == string(stateChanges) && !g.theApp().begun()
	for h := range of.itsHooks {
		if !stillBuilding || h.builds() {
			on = append(on, h.on(stream)...)
		}
	}
	return on
}

func (g *graph) subscribersOf(stream string) *subscribers {
	l := &subscribers{of: map[statustree.Node][]*trigger{}, to: map[heardIn][]*trigger{}}
	for n := range all[thing](g) {
		if on := g.triggersOn(n, stream); len(on) > 0 {
			l.of[n] = on
			for _, t := range on {
				in := heardIn{t.hook.Way().Turn, t.part}
				l.to[in] = append(l.to[in], t)
			}
		}
	}
	return l
}

func (g *graph) keepsSubscribers[T thing](of T, name string, called deed, to func(T) *subscribedTo, also ...isWithin) {
	listensAnew := func(n thing) bool { return !sameTriggers(g.triggersOn(n, name), to(of).triggersOf(n)) }
	to(of).keeper = g.builder(of, called, func(context.Context, *App, tryAgain) (ownChange[T], error) {
		if to(of).list.Load() != nil && !anyOf(all[thing](g), listensAnew) && !to(of).hasLost(g) {
			return nil, nil
		}
		return func(of T) error {
			to(of).list.Store(g.subscribersOf(name))
			return nil
		}, nil
	}, anyThing(func(part string) bool {
		return slices.ContainsFunc(g.withItsParts(part), listensAnew) || part == g.theApp().Key() && to(of).hasLost(g)
	}), also...)
}

func (g *graph) withItsParts(key string) (all []thing) {
	keys := []string{key}
	if kind, name, named := strings.Cut(key, ":"); named {
		for _, too := range whatComesTo(kind + ":") {
			keys = append(keys, too+name)
		}
	}
	for _, key := range keys {
		if n, is := g.exists.At(key).(thing); is {
			all = append(all, n)
		}
	}
	return all
}

func (g *graph) subscribedTo(stream string) *subscribedTo {
	if stream == string(stateChanges) {
		return &g.theApp().told
	}
	if n := known(g, &appStream{name: stream}); n != nil && n.lines == nil {
		return &n.told
	}
	_, read := g.streamCalled(stream)
	return &read.subscribedTo
}

func (g *graph) heard(ctx context.Context, stream string, evs ...occurrence.Observed) (by int) {
	to := g.listeningOnceBuilt(ctx, stream)
	var each []mainloop.Given
	for _, ev := range evs {
		each = append(each, given(to, ev)...)
	}
	g.loop.Gives(ctx, each...)
	return len(each)
}

func (g *graph) lacksAutomations() bool {
	return !g.dataFolder().looked(Hooks) && anyOf(all[*automation](g), func(n *automation) bool { return !n.TakenIn() })
}

func (g *graph) whoTakes(stream string) streams.WhoTakes {
	return func(ev occurrence.Observed) (names []string, known bool) {
		if g.loop.StillBuilds() || g.lacksAutomations() {
			return nil, false
		}
		list := g.subscribedTo(stream).list.Load()
		if list == nil {
			list = g.subscribersOf(stream)
		}
		for _, t := range list.to[fromTheOutside] {
			if t.endsInALine() && t.hears(ev) && t.takes(ev) {
				names = append(names, t.hook.of().Name())
			}
		}
		return names, true
	}
}

func (g *graph) listeningOnceBuilt(ctx context.Context, stream string) []*trigger {
	if g.loop.OnceBuilt(ctx) != nil {
		return g.subscribersOf(stream).to[fromTheOutside]
	}
	return g.subscribedTo(stream).hearing(fromTheOutside)
}

func (g *graph) hearsAChange(turn mainloop.Turn, part string, each func(t mainloop.Trigger)) {
	for _, t := range g.subscribedTo(string(stateChanges)).hearing(heardIn{turn, part}) {
		each(t)
	}
}

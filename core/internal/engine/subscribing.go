package engine

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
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
	return slices.ContainsFunc(s.listeners(), func(n statustree.Node) bool { return g.exists.At(n.Key()) != n })
}

func (g *graph) triggersOn(of thing, stream string) (on []trigger) {
	stillBuilding := stream == string(stateChanges) && !g.theApp().begun()
	for _, h := range of.itsHooks() {
		if stillBuilding && !h.builds() {
			continue
		}
		for _, t := range h.on() {
			if t.stream == stream {
				on = append(on, t)
			}
		}
	}
	return on
}

func (g *graph) subscribersOf(stream string) *subscribers {
	l := &subscribers{of: map[statustree.Node][]trigger{}, to: map[string][]trigger{}}
	for _, n := range all[thing](g) {
		if on := g.triggersOn(n, stream); len(on) > 0 {
			l.of[n] = on
			for _, t := range on {
				l.to[t.part] = append(l.to[t.part], t)
			}
		}
	}
	return l
}

func (g *graph) keepsSubscribers[T thing](of T, name string, called deed, to func(T) *subscribedTo, also ...fromStateChange) {
	listensAnew := func(n thing) bool { return !sameTriggers(g.triggersOn(n, name), to(of).triggersOf(n)) }
	to(of).keeper = g.builder(of, called, func(context.Context, *App, tryAgain) (ownChange[T], error) {
		if to(of).list.Load() != nil && !slices.ContainsFunc(all[thing](g), listensAnew) && !to(of).hasLost(g) {
			return nil, nil
		}
		return func(of T) error {
			to(of).list.Store(g.subscribersOf(name))
			return nil
		}, nil
	}, anyThing(func(part string) bool {
		n, is := g.exists.At(part).(thing)
		return is && (listensAnew(n) || n == thing(g.theApp()) && to(of).hasLost(g))
	}), also...)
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

func (g *graph) heard(ctx context.Context, stream string, evs ...occurrence.Observed) (jobs int) {
	c := g.toHandOn(ctx, stream, evs)
	g.disp.Take(c.jobs...)
	return len(c.jobs)
}

func (g *graph) toHandOn(ctx context.Context, stream string, evs []occurrence.Observed) *handedOn {
	var to []trigger
	if g.disp.OnceBuilt(ctx) != nil {
		to = g.subscribersOf(stream).to[anyPart]
	} else {
		to = g.subscribedTo(stream).hearing(anyPart)
	}
	c := &handedOn{stream: stream, evs: evs}
	for _, ev := range evs {
		c.given = append(c.given, given(to, ev))
	}
	_, read := g.streamCalled(stream)
	if !read.keepsItsLog() && !slices.ContainsFunc(slices.Concat(c.given...), g.isForAnEvent) {
		c.jobs = g.taken(slices.Concat(c.given...), time.Now())
	} else if err := g.writer.apply(c); err != nil {
		logf("what waits for events of %s can't all be kept: %v", stream, err)
	}
	return c
}

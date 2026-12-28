package engine

import (
	"context"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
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

func (s *subscribedTo) evaluatorsOf(n statustree.Node) []trigger {
	if l := s.list.Load(); l != nil {
		return l.evaluators[n]
	}
	return nil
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
	l := &subscribers{of: map[statustree.Node][]trigger{}, to: map[string][]trigger{}, evaluators: map[statustree.Node][]trigger{}}
	for _, n := range all[thing](g) {
		if stream == string(stateChanges) && g.theApp().isShown() {
			if l.evaluators[n] = g.theApp().told.evaluatorsOf(n); l.evaluators[n] == nil {
				l.evaluators[n] = n.tendedBy().evaluatorsOn()
			}
			for _, t := range l.evaluators[n] {
				l.to[t.part] = append(l.to[t.part], t)
			}
		}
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
	listensAnew := func(n thing) bool {
		return !sameTriggers(g.triggersOn(n, name), to(of).triggersOf(n)) || name == string(stateChanges) && g.theApp().isShown() && to(of).evaluatorsOf(n) == nil
	}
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
	if g.disp.OnceBuilt(ctx) != nil {
		return g.push(g.subscribersOf(stream).to[anyPart], evs...)
	}
	return g.push(g.subscribedTo(stream).hearing(anyPart), evs...)
}

func (g *graph) push(to []trigger, evs ...occurrence.Observed) int {
	var jobs []dispatch.Job
	for _, ev := range evs {
		jobs = append(jobs, given(to, ev)...)
	}
	g.disp.Take(jobs...)
	return len(jobs)
}

package engine

import (
	"context"
	"iter"
	"maps"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

const (
	whoHearsWhat = "who hears what"
	itsListeners = "who listens to it"
)

func (g *graph) listenersTo(stream string) (out []statustree.Node) {
	for _, h := range g.sequencer.WhoHears(stream) {
		if n := h.(Hook).of(); !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	slices.SortFunc(out, func(a, b statustree.Node) int { return strings.Compare(a.Key(), b.Key()) })
	return out
}

func (n *appNode) keepsTheSubscriptions(context.Context, *App, tryAgain) (ownChange[*appNode], error) {
	var hooks []sequencer.Hook
	var at int
	n.g.state.Between(func() { hooks, at = slices.Collect(maps.Keys(n.g.listsMoved)), n.g.state.Writes() })
	each := n.g.listsOf(hooks)
	return func(n *appNode) error {
		for h, is := range each {
			switch {
			case !n.g.listsMoved[h]:
				delete(each, h)
			case n.g.state.MovedSince(at, is.restsOn):
				each[h] = n.g.listOf(h.(Hook))
			}
		}
		return n.g.listens(each)
	}, nil
}

func (g *graph) listensFromNow(things iter.Seq[thing]) {
	var hooks []sequencer.Hook
	for n := range things {
		for h := range n.itsHooks {
			hooks = append(hooks, h)
		}
		for _, e := range n.tendedBy().each {
			hooks = append(hooks, e.hook)
		}
	}
	if err := g.listens(g.listsOf(hooks)); err != nil {
		g.movesLists(hooks...)
	}
}

func (g *graph) movesLists(of ...sequencer.Hook) {
	for _, h := range of {
		g.listsMoved[h] = true
	}
	g.state.Moved(partOf(theAppsKey, whoseListsMoved))
}

type list struct {
	hears   []sequencer.Topic
	restsOn []string
}

func (g *graph) listsOf(hooks []sequencer.Hook) map[sequencer.Hook]list {
	each := make(map[sequencer.Hook]list, len(hooks))
	for _, h := range hooks {
		each[h] = g.listOf(h.(Hook))
	}
	return each
}

func (g *graph) listens(each map[sequencer.Hook]list) error {
	hear := subscribing{}
	for h, is := range each {
		if !g.sequencer.HearsAlready(h, is.hears) {
			hear[h] = is.hears
		}
	}
	if err := g.subscribes(hear); err != nil {
		return err
	}
	g.state.ListenNoMore(func(yield func(any) bool) {
		for h := range each {
			if !yield(h) {
				return
			}
		}
	})
	for h, is := range each {
		delete(g.listsMoved, h)
		g.state.Listens(h, func() { g.movesLists(h) }, is.restsOn...)
	}
	return nil
}

func (g *graph) listensToWhatCame(came []thing) error {
	each := subscribing{}
	for _, h := range g.sequencer.Subscribers(g.standsNoMore) {
		each[h] = nil
	}
	maps.DeleteFunc(g.listsMoved, func(h sequencer.Hook, _ bool) bool { return g.standsNoMore(h) })
	g.state.NoMoreOf(func(by any) bool {
		if h, isList := by.(sequencer.Hook); isList {
			return g.standsNoMore(h)
		}
		n := by.(statustree.Node)
		return g.exists.At(n.Key()) != n
	})
	err := g.subscribes(each)
	g.listensFromNow(slices.Values(came))
	return err
}

type subscribing map[sequencer.Hook][]sequencer.Topic

func (g *graph) listOf(h Hook) list {
	app := g.theApp()
	switch h.Kind() {
	case sequencer.Evaluator:
		if !app.isShown() {
			return list{restsOn: []string{partOf(theAppsKey, thatItStarted)}}
		}
		hears, restsOn := h.itsList()
		return list{append([]sequencer.Topic{}, hears...), restsOn}
	case sequencer.Controller, sequencer.Unawaited, sequencer.Actuator:
		if !app.begun() {
			return list{restsOn: []string{partOf(theAppsKey, thatItBegan)}}
		}
	}
	hears, restsOn := h.itsList()
	if s, is := h.(*Sensor); is {
		can, restsToo := app.canLookWith(s)
		if !can {
			hears = slices.DeleteFunc(hears, func(t sequencer.Topic) bool { return t.From == itsTime })
		}
		restsOn = append(restsOn, restsToo...)
	}
	return list{hears, restsOn}
}

func (n *appNode) canLookWith(s *Sensor) (can bool, restsOn []string) {
	can, restsOn = n.runner.Load() != nil, []string{partOf(theAppsKey, whatRunsTheStreams)}
	if s.needsNoPath {
		can, restsOn = n.looks.Load() != nil, []string{n.looks.Triggers()[0].Name()}
	}
	if of, is := s.node.(definedByFile); is {
		taken := &of.fromFile().taken
		can, restsOn = can && taken.Load() != nil, append(restsOn, taken.Triggers()[0].Name())
	}
	return can, restsOn
}

func (g *graph) subscribes(each subscribing) error {
	if len(each) == 0 {
		return nil
	}
	return g.sequencer.Subscribe(each)
}

func (g *graph) hearersMoved(of []string) {
	g.state.Moved(partOf(theAppsKey, whoHearsWhat))
	for _, stream := range of {
		if n, _ := g.streamCalled(stream); n != nil {
			g.state.Moved(partOf(n.Key(), itsListeners), n.Key())
		}
	}
}

func (g *graph) evaluated(yield func(thing, evaluates) bool) {
	for n := range all[thing](g) {
		for _, e := range n.tendedBy().each {
			if !yield(n, e) {
				return
			}
		}
	}
}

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
	return func(n *appNode) error { return n.g.listens(slices.Collect(maps.Keys(n.g.listsMoved))) }, nil
}

func (g *graph) listensFromNow(things iter.Seq[thing]) {
	var hooks []sequencer.Hook
	for n := range things {
		for h := range n.itsHooks {
			hooks = append(hooks, h)
		}
		for _, e := range n.tendedBy().each {
			hooks = append(hooks, e.hook, e.stream)
		}
	}
	if err := g.listens(hooks); err != nil {
		g.movesLists(hooks...)
	}
}

func (g *graph) movesLists(of ...sequencer.Hook) {
	for _, h := range of {
		g.listsMoved[h] = true
	}
	g.state.Moved(partOf(theAppsKey, whoseListsMoved))
}

func (g *graph) listens(hooks []sequencer.Hook) error {
	hear, restOn := subscribing{}, make(map[sequencer.Hook][]string, len(hooks))
	for _, h := range hooks {
		hears, restsOn := g.listOf(h.(Hook))
		if restOn[h] = restsOn; !g.sequencer.HearsAlready(h, hears) {
			hear[h] = hears
		}
	}
	if err := g.subscribes(hear); err != nil {
		return err
	}
	for h, pieces := range restOn {
		delete(g.listsMoved, h)
		g.state.ListensNoMore(h)
		g.state.Listens(h, func() { g.movesLists(h) }, pieces...)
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

func (g *graph) listOf(h Hook) (hears []sequencer.Topic, restsOn []string) {
	app := g.theApp()
	switch h.Kind() {
	case sequencer.Evaluator, sequencer.Stream:
		if !app.isShown() {
			return nil, []string{partOf(theAppsKey, thatItStarted)}
		}
		hears, restsOn = h.itsList()
		return append([]sequencer.Topic{}, hears...), restsOn
	case sequencer.Controller, sequencer.Unawaited, sequencer.Actuator:
		if !app.begun() {
			return nil, []string{partOf(theAppsKey, thatItBegan)}
		}
	}
	return h.itsList()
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

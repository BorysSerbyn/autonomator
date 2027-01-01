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
	lists := &n.g.lists
	var moved []sequencer.Hook
	n.g.writer.betweenChanges(func() { moved = lists.Renews() })
	is := n.g.listsOf(moved)
	return func(n *appNode) error {
		gone := func(h sequencer.Hook) bool { return !lists.HasMoved(h) }
		maps.DeleteFunc(is.hears, func(h sequencer.Hook, _ []sequencer.Topic) bool { return gone(h) })
		maps.DeleteFunc(is.restOn, func(h sequencer.Hook, _ []string) bool { return gone(h) })
		err := n.g.listens(is)
		if again := lists.Renewed(); again && err == nil {
			n.g.saysWhoseListsMoved()
		}
		return err
	}, nil
}

func (g *graph) saysWhoseListsMoved() {
	g.writer.says(change{partOf(theAppsKey, whoseListsMoved), whoeverNamesIt})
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
	if err := g.listens(g.listsOf(hooks)); err != nil {
		g.lists.Move(slices.Values(hooks))
		g.saysWhoseListsMoved()
	}
}

type lists struct {
	hears  subscribing
	restOn map[sequencer.Hook][]string
}

func (g *graph) listsOf(hooks []sequencer.Hook) lists {
	is := lists{subscribing{}, make(map[sequencer.Hook][]string, len(hooks))}
	for _, h := range hooks {
		hears, restsOn := g.listOf(h.(Hook))
		if is.restOn[h] = restsOn; !g.sequencer.HearsAlready(h, hears) {
			is.hears[h] = hears
		}
	}
	return is
}

func (g *graph) listens(is lists) error {
	if err := g.subscribes(is.hears); err != nil {
		return err
	}
	for h, pieces := range is.restOn {
		g.lists.RestsOn(h, pieces)
	}
	return nil
}

func (g *graph) listensToWhatCame(came []thing) error {
	each := subscribing{}
	for _, h := range g.sequencer.Subscribers(g.standsNoMore) {
		each[h] = nil
	}
	g.lists.Forget(g.standsNoMore)
	g.wider.Forget(func(by statustree.Node) bool { return g.exists.At(by.Key()) != by })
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
	moved, err := g.sequencer.Subscribe(each)
	if err != nil {
		return err
	}
	g.writer.says(change{partOf(theAppsKey, whoHearsWhat), whoeverNamesIt})
	for _, from := range moved {
		if of, _ := g.streamCalled(from); of != nil {
			g.writer.says(change{partOf(of.Key(), itsListeners), itsOwn})
		}
	}
	return nil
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

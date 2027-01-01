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

const whoseListsMoved = "whose lists moved"

func (g *graph) whoseListsMove(told map[string]bool) (stream string, so bool) {
	return partOf(theAppsKey, whoseListsMoved), g.writer.lists.Changed(maps.Keys(told))
}

func (n *appNode) keepsTheSubscriptions(context.Context, *App, tryAgain) (ownChange[*appNode], error) {
	return func(n *appNode) error { return n.g.listen(n.g.writer.lists.Moved()) }, nil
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
	if err := g.listen(hooks); err != nil {
		g.writer.lists.Move(slices.Values(hooks))
		g.writer.says(change{partOf(theAppsKey, whoseListsMoved), whoeverNamesIt})
	}
}

func (g *graph) listen(hooks []sequencer.Hook) error {
	each, rests := subscribing{}, make([][]string, len(hooks))
	for i, h := range hooks {
		is, restsOn := g.listOf(h.(Hook))
		if rests[i] = restsOn; !g.sequencer.HearsAlready(h, is) {
			each[h] = is
		}
	}
	if err := g.subscribes(each); err != nil {
		return err
	}
	for i, h := range hooks {
		g.writer.lists.RestsOn(h, rests[i])
	}
	return nil
}

func (g *graph) listensToWhatCame(came []thing) error {
	each := subscribing{}
	for _, h := range g.sequencer.Subscribers(g.standsNoMore) {
		each[h] = nil
		g.writer.lists.Forget(h)
	}
	err := g.subscribes(each)
	g.listensFromNow(slices.Values(came))
	return err
}

type subscribing map[sequencer.Hook][]sequencer.Topic

func (g *graph) listOf(h Hook) (hears []sequencer.Topic, restsOn []string) {
	app, works := g.theApp(), h.Kind() == sequencer.Evaluator || h.Kind() == sequencer.Stream
	if works && !app.isShown() {
		return nil, []string{partOf(theAppsKey, thatItStarted)}
	}
	hears, restsOn = h.itsList()
	if !works && h.Kind() != sequencer.Builder && !app.begun() {
		hears = slices.DeleteFunc(hears, func(t sequencer.Topic) bool { return t.From == stateChanges })
		restsOn = append(restsOn, partOf(theAppsKey, thatItBegan))
	}
	switch {
	case len(hears) > 0:
		return hears, restsOn
	case works:
		return []sequencer.Topic{}, restsOn
	}
	return nil, restsOn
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

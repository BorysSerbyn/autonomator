package engine

import (
	"context"
	"iter"
	"maps"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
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
	var hooks []Hook
	for n := range things {
		hooks = slices.AppendSeq(hooks, n.itsHooks)
		for _, e := range n.tendedBy().each {
			hooks = append(hooks, e.hook, e.stream)
		}
	}
	if err := g.listen(hooks); err != nil {
		g.writer.lists.Move(hooks...)
		g.writer.says(change{partOf(theAppsKey, whoseListsMoved), whoeverNamesIt})
	}
}

func (g *graph) listen(hooks []Hook) error {
	each := subscribing{}
	for _, h := range hooks {
		if is := g.asksToHear(h); !g.sequencer.HearsAlready(h, is) {
			each[h] = is
		}
	}
	if err := g.subscribes(each); err != nil {
		return err
	}
	for _, h := range hooks {
		g.writer.lists.RestsOn(h, h.listRestsOn())
	}
	return nil
}

func (g *graph) whatsGoneListensNoMore() error {
	each := subscribing{}
	for _, h := range g.sequencer.Subscribers(g.standsNoMore) {
		each[h] = nil
		g.writer.lists.Forget(h.(Hook))
	}
	return g.subscribes(each)
}

type subscribing map[sequencer.Hook][]sequencer.Topic

func (g *graph) asksToHear(h Hook) (of []sequencer.Topic) {
	switch app := g.theApp(); {
	case h.Kind() == sequencer.Evaluator || h.Kind() == sequencer.Stream:
		if app.isShown() {
			return append([]sequencer.Topic{}, h.hearsOf()...)
		}
		return nil
	case h.Kind() == sequencer.Builder || app.begun():
		return h.hearsOf()
	}
	for _, t := range h.hearsOf() {
		if t.From != stateChanges {
			of = append(of, t)
		}
	}
	return of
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

func (g *graph) lacksAutomations() bool {
	return !g.dataFolder().looked(Hooks) && anyOf(all[*automation](g), func(n *automation) bool { return !n.TakenIn() })
}

func (g *graph) whoTakes(stream string) streams.WhoTakes {
	return func(ev occurrence.Observed) (names []string, known bool) {
		if g.sequencer.StillBuilds() || g.lacksAutomations() {
			return nil, false
		}
		ev.Stream = stream
		for _, h := range g.sequencer.WhoHears(stream) {
			if n, is := h.(Hook).of().(*automation); is && h.Wants(ev, false) && n.takes(ev) {
				names = append(names, n.name)
			}
		}
		return names, true
	}
}

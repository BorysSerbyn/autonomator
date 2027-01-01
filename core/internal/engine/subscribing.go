package engine

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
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

type subscribing map[sequencer.Hook][]sequencer.Topic

func (g *graph) asksToHear(h Hook) (of []sequencer.Topic) {
	if h.Kind() == sequencer.Builder || g.theApp().begun() {
		return h.hearsOf()
	}
	for _, t := range h.hearsOf() {
		if t.From != stateChanges {
			of = append(of, t)
		}
	}
	return of
}

func (g *graph) subscribesAnew(thingNamed string) bool {
	n, _ := g.exists.At(thingNamed).(thing)
	return n != nil && (len(g.toSubscribeAnew(n, false)) > 0 || !g.isWired(n))
}

func (g *graph) toSubscribeAnew(n thing, all bool) subscribing {
	anew := subscribing{}
	for h := range n.itsHooks {
		if !all && h.alwaysHearsTheSame() && g.sequencer.Hears(h) {
			continue
		}
		if is := g.asksToHear(h); !g.sequencer.HearsAlready(h, is) {
			anew[h] = is
		}
	}
	return anew
}

func (g *graph) isWired(n thing) bool {
	each := n.tendedBy().each
	return len(each) == 0 || !g.theApp().isShown() || each[0].puts.Wired().Along == n.along()
}

func (n *appNode) keepsTheSubscriptions(_ context.Context, _ *App, by sequencer.Fired) (ownChange[*appNode], error) {
	each, wired := subscribing{}, map[evaluating.Heard]evaluating.Wiring{}
	isNamed, everything := n.namedIn(by.Observed)
	for of := range all[thing](n.g) {
		if isNamed(of.Key()) {
			maps.Copy(each, n.g.toSubscribeAnew(of, everything))
		}
		if along := of.along(); !n.g.isWired(of) {
			for _, e := range of.tendedBy().each {
				inputs := evaluating.Now(e.hook.triggers)
				wired[e.puts] = evaluating.Wiring{Hears: eachTriggerOf(inputs), Along: along}
				each[e.hook], each[e.stream] = topicsOf(inputs), []sequencer.Topic{{From: e.hook.Name()}}
			}
		}
	}
	if isNamed(partOf(n.Key(), whatExists)) {
		for _, h := range n.g.sequencer.Subscribers(n.g.standsNoMore) {
			each[h] = nil
		}
	}
	if len(each) == 0 {
		return nil, nil
	}
	return func(n *appNode) error {
		if err := n.g.subscribes(each); err != nil {
			return err
		}
		for puts, as := range wired {
			puts.Wires(as)
		}
		return nil
	}, nil
}

func (n *appNode) namedIn(evs []sequencer.Event) (isNamed func(part string) bool, everything bool) {
	named := map[string]bool{}
	for _, ev := range evs {
		for _, p := range ev.Parts {
			named[p.Name] = true
		}
	}
	everything = len(named) == 0 || named[partOf(n.Key(), thatItBegan)] || n.keeper.whyFailed() != ""
	return func(part string) bool { return everything || named[part] }, everything
}

func (g *graph) subscribes(each subscribing) error {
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

func eachTriggerOf(inputs []fromInput) []evaluating.Trigger {
	triggers := make([]evaluating.Trigger, len(inputs))
	for i, in := range inputs {
		triggers[i] = in.Trigger
	}
	return triggers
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
			if h.(Hook).takes(ev) {
				names = append(names, h.(Hook).of().Name())
			}
		}
		return names, true
	}
}

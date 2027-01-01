package engine

import (
	"context"
	"errors"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

const whatJustHappened = "what just happened"

type happening struct{ on, what string }

var (
	changedOutside  = happening{whatJustHappened, "changed outside"}
	wasRefused      = happening{whatJustHappened, "was refused"}
	isSetUpAnew     = happening{whatJustHappened, "is set up differently than it was read"}
	isAboutToBeUsed = happening{whatJustHappened, "is about to be used"}
	theAppStarts    = happening{whatJustHappened, "is starting"}
	theAppBegan     = happening{whatJustHappened, "began"}
	theAppStarted   = happening{whatJustHappened, "started"}
	usesAnotherPath = happening{whatJustHappened, "uses another PATH"}
)

func (h happening) to[T statustree.Node](things ...T) (evs []sequencer.Event) {
	for _, n := range things {
		evs = append(evs, sequencer.Event{Stream: h.on, Type: h.what, Parts: []occurrence.Part{{Name: n.Key()}}})
	}
	return evs
}

func (h happening) about(n statustree.Node) fromOutside {
	return fromOutside{Stream: h.on, Event: h.what, about: n.Key()}
}

func (g *graph) says(ctx context.Context, evs []sequencer.Event) error {
	return errors.Join(g.sequencer.Heard(ctx, false, evs...)(ctx), g.sequencer.OnceBuilt(ctx))
}

func (g *graph) onceDone(ctx context.Context, hooks ...Hook) error {
	all := make([]sequencer.Hook, len(hooks))
	for i, h := range hooks {
		all[i] = h
	}
	return errors.Join(g.sequencer.OnceDone(ctx, all...), g.sequencer.OnceBuilt(ctx))
}

func (g *graph) follows(ctx context.Context, evs []sequencer.Event) error {
	return g.sequencer.Follows(ctx, evs...)(ctx)
}

func (g *graph) followsForAMinute(ctx context.Context, evs []sequencer.Event) error {
	enough, done := aMinuteAtMost(ctx)
	defer done()
	return g.follows(enough, evs)
}

func (f *flow[In, Out]) alsoHears(each ...fromOutside) *flow[In, Out] {
	f.told = append(f.told, each...)
	return f
}

func (f *flow[In, Out]) alsoHearsWhileOn(each ...fromOutside) *flow[In, Out] {
	on := evaluating.Now(f.triggers)[0].only()
	for _, t := range each {
		f.told = append(f.told, t.onlyWhile(on))
	}
	return f
}

func looksWhenTold(s *Sensor) {
	s.alsoHearsWhileOn(isAboutToBeUsed.about(s.node), theAppStarted.about(&appNode{}), aCheckOfEverything.about(&appNode{}),
		isSetUpAnew.about(s.node).bringing(func(occurrence.Observed) bool { return s.outdated != nil && s.outdated() }))
}

func (f *flow[In, Out]) isLocal() *flow[In, Out] {
	return f.alsoHearsWhileOn(theAppStarts.about(&appNode{}), whatsLeftToSetUp.about(&appNode{}))
}

func (f *flow[In, Out]) outdatedWhile(so func() bool) *flow[In, Out] {
	f.outdated = so
	return f
}

func readsAfresh(by sequencer.Fired) bool {
	return by.ByHand || slices.ContainsFunc(by.Observed, func(ev sequencer.Event) bool { return ev.Stream != theClock })
}

func (g *graph) readsWhatsOutdated(ctx context.Context) error {
	var outdated []statustree.Node
	for n := range all[thing](g) {
		if slices.ContainsFunc(n.tendedBy().sensors, func(s Hook) bool { return s.Wants(isSetUpAnew.to(n)[0], false) }) {
			outdated = append(outdated, n)
		}
	}
	return g.followsForAMinute(ctx, isSetUpAnew.to(outdated...))
}

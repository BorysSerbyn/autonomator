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

func (h happening) about(key string) fromOutside {
	return fromOutside{Stream: h.on, Event: h.what, about: key}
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
	s.alsoHearsWhileOn(isAboutToBeUsed.about(s.node.Key()), theAppStarted.about(theAppsKey), aCheckOfEverything.about(theAppsKey), isSetUpAnew.about(s.node.Key()))
	s.onlyIf(isSetUpAnew, func() bool { return s.outdated != nil && s.outdated() })
}

func (f *flow[In, Out]) onlyIf(h happening, so func() bool) *flow[In, Out] {
	act := f.act
	f.act = func(ctx context.Context, a *App, by sequencer.Fired) (out Out, err error) {
		if len(by.Observed) > 0 && !so() && !slices.ContainsFunc(by.Observed, func(ev sequencer.Event) bool { return ev.Stream != h.on || ev.Type != h.what }) {
			return out, nil
		}
		return act(ctx, a, by)
	}
	return f
}

func (f *flow[In, Out]) isLocal() *flow[In, Out] {
	return f.alsoHearsWhileOn(theAppStarts.about(theAppsKey), whatsLeftToSetUp.about(theAppsKey))
}

func (f *flow[In, Out]) outdatedWhile(so func() bool) *flow[In, Out] {
	f.outdated = so
	return f
}

func readsAfresh(by sequencer.Fired) bool {
	return slices.ContainsFunc(by.Observed, func(ev sequencer.Event) bool { return ev.Stream != theClock })
}

func (g *graph) readsWhatsOutdated(ctx context.Context) error {
	var outdated []statustree.Node
	for n := range all[thing](g) {
		if slices.ContainsFunc(n.tendedBy().sensors, func(h Hook) bool { s := h.(*Sensor); return s.inForce() && s.outdated != nil && s.outdated() }) {
			outdated = append(outdated, n)
		}
	}
	return g.followsForAMinute(ctx, isSetUpAnew.to(outdated...))
}

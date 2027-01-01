package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

const whatJustHappened = "what just happened"

type happening struct{ on, what string }

var (
	changedOutside    = happening{whatJustHappened, "changed outside"}
	isSetUpAnew       = happening{whatJustHappened, "is set up differently than it was read"}
	itsFilesAreNeeded = happening{whatJustHappened, "its files are about to be used"}
	theAppStarts      = happening{whatJustHappened, "is starting"}
	theAppBegan       = happening{whatJustHappened, "began"}
	theAppStarted     = happening{whatJustHappened, "started"}
)

func (h happening) to[T statustree.Node](things ...T) (evs []sequencer.Event) {
	for _, n := range things {
		evs = append(evs, sequencer.Event{Stream: h.on, Type: h.what, About: n.Key()})
	}
	return evs
}

func (h happening) about(key string) fromOutside {
	return fromOutside{Stream: h.on, Event: h.what, about: key, isNews: true}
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

func (f *flow[In, Out]) alsoHears(each ...In) *flow[In, Out] {
	f.triggers = evaluating.Fixed(append(evaluating.Now(f.triggers), each...))
	return f
}

func whileOn(s *Sensor, each ...fromOutside) *Sensor {
	on := evaluating.Now(s.triggers)[0].while
	for i := range each {
		each[i] = each[i].onlyWhile(on)
	}
	return s.alsoHears(each...)
}

func looksWhenTold(s *Sensor) {
	whileOn(s, theAppStarted.about(theAppsKey), aCheck.about(theAppsKey), isSetUpAnew.about(s.node.Key()))
	s.heeds = func(ev sequencer.Event) bool {
		return ev.Stream != isSetUpAnew.on || ev.Type != isSetUpAnew.what || s.outdated != nil && s.outdated()
	}
}

func local(s *Sensor) *Sensor {
	return whileOn(s, theAppStarts.about(theAppsKey), whatsLeftToSetUp.about(theAppsKey))
}

func (f *flow[In, Out]) outdatedWhile(so func() bool) *flow[In, Out] {
	f.outdated = so
	return f
}

func readsAfresh(by sequencer.Fired) bool {
	return slices.ContainsFunc(by.Observed, func(ev sequencer.Event) bool { return ev.Stream != theClock })
}

func (f *flow[In, Out]) isToReadAnew() bool {
	if f.outdated == nil || !f.outdated() {
		return false
	}
	hears, _ := f.itsList()
	return len(hears) > 0
}

func mayKeepItsReading(h Hook, by sequencer.Fired) bool {
	return !readsAfresh(by) && h.whyFailed() == ""
}

func (g *graph) readsWhatsOutdated(ctx context.Context) error {
	enough, done := aMinuteAtMost(ctx)
	defer done()
	for {
		began, outdated := time.Now(), g.whatsOutdated()
		if err := g.follows(enough, isSetUpAnew.to(outdated...)); err != nil || !g.actedSince(began, outdated) {
			return err
		}
	}
}

func (g *graph) whatsOutdated() (outdated []thing) {
	for n := range all[thing](g) {
		if slices.ContainsFunc(n.tendedBy().sensors, func(h Hook) bool { return h.(*Sensor).isToReadAnew() }) {
			outdated = append(outdated, n)
		}
	}
	return outdated
}

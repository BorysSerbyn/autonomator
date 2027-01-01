package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
)

func (f *flow[In, Out]) alsoHears(each ...In) *flow[In, Out] {
	f.triggers = evaluating.Fixed(append(evaluating.Now(f.triggers), each...))
	return f
}

func needsNoPath(s *Sensor) *Sensor {
	s.needsNoPath = true
	return s
}

func local(s *Sensor) *Sensor {
	s.isLocal = true
	return needsNoPath(s).alsoHears(whatsLeftToSetUp.about(theAppsKey).onlyWhile(evaluating.Now(s.triggers)[0].while))
}

func (g *graph) onceLooked(ctx context.Context, which func(*Sensor) bool) error {
	if err := g.sequencer.OnceBuilt(ctx); err != nil {
		return err
	}
	var hooks []Hook
	for n := range all[thing](g) {
		for _, h := range n.tendedBy().sensors {
			if s := h.(*Sensor); which(s) {
				hooks = append(hooks, s)
			}
		}
	}
	return g.onceDone(ctx, hooks...)
}

func readsAfresh(by sequencer.Fired) bool {
	return slices.ContainsFunc(by.Observed, func(ev sequencer.Event) bool { return ev.Stream != itsTime })
}

func mayKeepItsReading(h Hook, by sequencer.Fired) bool {
	return !readsAfresh(by) && h.whyFailed() == ""
}

func (f *flow[In, Out]) outdatedWhile(so func() bool) *flow[In, Out] {
	f.outdated = so
	return f
}

func (g *graph) readsWhatsOutdated(ctx context.Context) error {
	enough, done := aMinuteAtMost(ctx)
	defer done()
	for {
		began, outdated := time.Now(), g.whatsOutdated()
		if err := g.follows(enough, whatIsOutdated.to(outdated...)); err != nil || !g.actedSince(began, outdated) {
			return err
		}
	}
}

func (g *graph) whatsOutdated() (outdated []thing) {
	for n := range all[thing](g) {
		if slices.ContainsFunc(n.tendedBy().sensors, func(h Hook) bool { return h.(*Sensor).isOutdated() }) {
			outdated = append(outdated, n)
		}
	}
	return outdated
}

func (g *graph) onceDone(ctx context.Context, hooks ...Hook) error {
	all := make([]sequencer.Hook, len(hooks))
	for i, h := range hooks {
		all[i] = h
	}
	return errors.Join(g.sequencer.OnceDone(ctx, all...), g.sequencer.OnceBuilt(ctx))
}

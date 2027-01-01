package engine

import (
	"context"
	"errors"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

const aTest = "a test"

type givenByATest struct {
	Hook
	evs []occurrence.Observed
	by  *sequencer.Sequencer
}

func (h *givenByATest) Wants(ev occurrence.Observed, _ bool) (occurrence.Observed, bool) {
	return ev, ev.Stream == aTest
}

func (h *givenByATest) Fire(ctx context.Context, by sequencer.Fired) error {
	_, _ = h.by.Subscribe(map[sequencer.Hook][]sequencer.Topic{h: nil})
	by.Observed = h.evs
	return h.Hook.Fire(ctx, by)
}

func gives(ctx context.Context, s *sequencer.Sequencer, h Hook, evs ...occurrence.Observed) (ended func(ctx context.Context) error) {
	_ = s.OnceBuilt(ctx)
	is := &givenByATest{h, evs, s}
	if _, err := s.Subscribe(map[sequencer.Hook][]sequencer.Topic{is: {{From: aTest, What: h.Name()}}}); err != nil {
		panic(err)
	}
	return s.Heard(ctx, false, occurrence.Observed{Stream: aTest, About: h.Name()})
}

func (g *graph) asksFor(ctx context.Context, hooks ...Hook) (ran func(ctx context.Context) error) {
	each := make([]func(context.Context) error, len(hooks))
	for i, h := range hooks {
		each[i] = gives(ctx, g.sequencer, h, occurrence.Observed{Stream: aTest})
	}
	return func(ctx context.Context) error {
		var errs []error
		for _, ended := range each {
			errs = append(errs, ended(ctx))
		}
		return errors.Join(append(errs, g.onceDone(ctx, hooks...))...)
	}
}

func (g *graph) run(ctx context.Context, hooks ...Hook) error { return g.asksFor(ctx, hooks...)(ctx) }

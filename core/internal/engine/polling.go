package engine

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

func (g *graph) polls(s *Stream) {
	while := evaluating.Of1(&s.goal.NamedValue, (*toRun).isPolled)
	own(g, s, sequencer.Sensor, does("poll stream "+s.name).shortly("poll it").unawaited(), []fromOutside{everyTick.onlyWhile(while), aCheck.about(s.Key()).onlyWhile(while)}, changing[*Stream](s.poll).of(s)).lasts = func() time.Duration {
		if should := s.goal.Load(); should.isPolled() {
			return WakeSettle + should.of.(*streamDefinition).Timeout + time.Minute
		}
		return time.Minute
	}
}

func (s *Stream) poll(ctx context.Context, _ *App, by sequencer.Fired) (ownChange[*Stream], error) {
	should := s.goal.Load()
	if !should.isPolled() || s.g.lacksAutomations() {
		return nil, nil
	}
	is, last := s.program(should.of), s.state().PolledAt(readsAfresh(by))
	if left := is.Interval - sysenv.WallSince(last); left > 0 {
		beforeTheNextTick(by, left)
		return nil, nil
	}
	if sysenv.Slept(last) && !sysenv.Wait(ctx, WakeSettle) || !sysenv.FullyAwake() {
		return nil, nil
	}
	ctx, done := s.g.onlyWhile(ctx, func() bool { return s.goal.Load() == should && s.g.exists.At(s.Key()) == statustree.Node(s) })
	defer done()
	came := is.Poll(ctx, s.readsFrom(), logf)
	if ctx.Err() != nil {
		return nil, nil
	}
	beforeTheNextTick(by, is.Interval)
	return func(w state.Write, s *Stream) error { return s.takes(w, s.name, came) }, nil
}

func beforeTheNextTick(by sequencer.Fired, after time.Duration) {
	if after < occurrence.TickEvery {
		by.Again(after)
	}
}

func (g *graph) onlyWhile(ctx context.Context, so func() bool) (while context.Context, done context.CancelFunc) {
	while, done = context.WithCancel(ctx)
	go func() {
		defer done()
		_ = g.state.Until(while, func() bool { return !so() })
	}()
	return while, done
}

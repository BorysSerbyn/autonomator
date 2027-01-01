package engine

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

func (g *graph) polls(s *Stream) {
	while := evaluating.Of1(&s.goal.namedValue, (*toRun).isPolled)
	own(g, s, sequencer.Sensor, does("poll stream "+s.name).shortly("poll it").unawaited(), []fromOutside{everyTick.onlyWhile(while), aCheck.about(s.Key()).onlyWhile(while)}, changing[*Stream](s.poll).of(s)).lasts = func() time.Duration {
		return WakeSettle + s.definition.Load().Timeout + time.Minute
	}
}

func (s *Stream) poll(ctx context.Context, _ *App, by sequencer.Fired) (ownChange[*Stream], error) {
	should := s.goal.Load()
	if !should.isPolled() {
		return nil, nil
	}
	is, last := s.opens(should.of), s.state().PolledAt(readsAfresh(by))
	if left := is.Interval - sysenv.WallSince(last); left > 0 {
		beforeTheNextTick(by, left)
		return nil, nil
	}
	if sysenv.Slept(last) && !sysenv.Wait(ctx, WakeSettle) || !sysenv.FullyAwake() {
		return nil, nil
	}
	ctx, done := s.g.onlyWhile(ctx, func() bool { return s.goal.Load() == should && s.g.exists.At(s.Key()) == statustree.Node(s) })
	defer done()
	came := is.Poll(ctx, s.log().Cursor(), logf)
	if ctx.Err() != nil {
		return nil, nil
	}
	beforeTheNextTick(by, is.Interval)
	return func(s *Stream) error { return s.takes(s.g, s, s.name, came) }, nil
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
		for changed := g.state.Changes(); so(); changed = g.state.Changes() {
			select {
			case <-changed:
			case <-while.Done():
				return
			}
		}
	}()
	return while, done
}

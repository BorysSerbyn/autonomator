package engine

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

func (s *Stream) isPolled() {
	while := s.runs.IsPolled()
	looper.Sensor(s, looper.Does("poll stream "+s.name).Shortly("poll it").InItsOwnTime().WithinWhat(func() time.Duration {
		if should := s.runs.Polled(); should != nil {
			return WakeSettle + should.Of.(*streamDefinition).Timeout + time.Minute
		}
		return time.Minute
	}), s.poll, everyTick.OnlyWhile(while), aCheck.about(s).OnlyWhile(while))
}

func (s *Stream) poll(ctx context.Context, by looper.Fired) (looper.Change[*Stream], error) {
	should := s.runs.Polled()
	if should == nil || s.g.lacksAutomations() {
		return nil, nil
	}
	is, last := s.program(should.Of), s.state().PolledAt(readsAfresh(by))
	if left := is.Interval - sysenv.WallSince(last); left > 0 {
		beforeTheNextTick(by, left)
		return nil, nil
	}
	if sysenv.Slept(last) && !sysenv.Wait(ctx, WakeSettle) || !sysenv.FullyAwake() {
		return nil, nil
	}
	ctx, done := s.g.onlyWhile(ctx, func() bool { return s.runs.Polled() == should && s.g.thingAt(s.Key()) == thing(s) })
	defer done()
	came := is.Poll(ctx, s.readsFrom(), logf)
	if ctx.Err() != nil {
		return nil, nil
	}
	beforeTheNextTick(by, is.Interval)
	return func(w looper.Write, s *Stream) error { return s.takes(w, s.name, came) }, nil
}

func beforeTheNextTick(by looper.Fired, after time.Duration) {
	if after < occurrence.TickEvery {
		by.Again(after)
	}
}

func (g *graph) onlyWhile(ctx context.Context, so func() bool) (while context.Context, done context.CancelFunc) {
	while, done = context.WithCancel(ctx)
	go func() {
		defer done()
		_ = g.Until(while, func() bool { return !so() })
	}()
	return while, done
}

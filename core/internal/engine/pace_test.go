package engine

import (
	"context"
	"errors"
	"os"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func TestAnActuatorRunsAtItsPace(t *testing.T) {
	broke := errors.New("it broke")
	type step struct {
		request string
		after   time.Duration
		fails   error
		runs    int
		failed  bool
		idle    bool
	}
	for name, c := range map[string]struct {
		pace  pace
		steps []step
	}{
		"a failure is tried again after its wait, or at the next trigger": {pace{retryAfter: 5 * time.Minute}, []step{
			{fails: broke, runs: 1, failed: true}, {after: time.Minute, fails: broke, runs: 2, failed: true}, {after: 4 * time.Minute, fails: broke, runs: 3, failed: true},
			{after: 6 * time.Minute, runs: 5}, {after: time.Hour, runs: 6}}},
		"with no wait of its own, a failure is over until the next trigger": {pace{}, []step{
			{fails: broke, runs: 1, failed: true}, {after: time.Hour, runs: 2}}},
		"with nothing left to do, a failure is over": {pace{}, []step{
			{fails: broke, runs: 1, failed: true}, {idle: true, runs: 1}}},
		"a request is acted on once, and its failure stands until the next": {pace{}, []step{
			{request: "first", fails: broke, runs: 1, failed: true}, {request: "first", after: time.Second, runs: 1, failed: true}, {request: "first", after: time.Hour, runs: 1, failed: true},
			{request: "second", runs: 2}, {request: "second", after: time.Hour, runs: 2}}},
		"it acts no oftener than it says": {pace{atMostEvery: time.Second}, []step{
			{runs: 1}, {after: 100 * time.Millisecond, runs: 1}, {after: 100 * time.Millisecond, runs: 1}, {after: time.Second, runs: 2}, {after: time.Minute, runs: 4}}},
		"a trigger with nothing to do delays nothing": {pace{atMostEvery: time.Second}, []step{
			{runs: 1}, {after: time.Minute, idle: true, runs: 1}, {after: 100 * time.Millisecond, runs: 2}}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := testApp(t)
				var now atomic.Pointer[step]
				var runs atomic.Int32
				h := a.graph.actuator(a.graph.mcpEndpoint(), does("try"), said.Text{}, c.pace, func(*App) toOutside {
					if now.Load().idle {
						return toOutside{}
					}
					return doing(func(context.Context) error { runs.Add(1); return now.Load().fails }).onceFor(now.Load().request)
				}, changeTo(a.graph.mcpEndpoint()))
				ctx, cancel := context.WithCancel(context.Background())
				l := onALoopOfItsOwn(ctx)
				for i, s := range c.steps {
					time.Sleep(s.after)
					synctest.Wait()
					now.Store(&s)
					l.Gives(ctx, sequencer.Given{To: h})
					synctest.Wait()
					if runs := int(runs.Load()); runs != s.runs {
						t.Errorf("step %d: %d runs, not %d", i, runs, s.runs)
					}
					if (h.whyFailed() != "") != s.failed {
						t.Errorf("step %d: failed %v, not %v", i, h.whyFailed(), s.failed)
					}
				}
				cancel()
				l.Going.Wait()
			})
		})
	}
}

func TestAStateFileIsWrittenAtOnceAfterATriggerThatChangedNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := testApp(t)
		writeUntrusted(t, a, "standup", "")
		if err := a.TrustNow("standup"); err != nil {
			t.Fatal(err)
		}
		h := hookNamed(a.graph, "keep the state file of automation standup").(*Actuator)
		file := a.Layout.StateOf(automationKey + "standup")
		ctx, cancel := context.WithCancel(context.Background())
		l := onALoopOfItsOwn(ctx)
		defer l.Going.Wait()
		defer cancel()
		saved := func() bool {
			l.Gives(ctx, sequencer.Given{To: h})
			synctest.Wait()
			_, err := os.Stat(file)
			return err == nil
		}
		if !saved() || h.last != (lastRun{}) {
			t.Fatalf("it was as it should be, and yet a run was recorded: %+v", h.last)
		}
		for _, at := range []struct {
			what string
			want bool
		}{{"just after a trigger that changed nothing", true}, {"just after it was written", false}} {
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
			if got := saved(); got != at.want {
				t.Fatalf("%s: written %v, not %v", at.what, got, at.want)
			}
		}
		time.Sleep(savingEvery)
		synctest.Wait()
		if _, err := os.Stat(file); err != nil {
			t.Fatalf("a second later: %v", err)
		}
	})
}

func TestAnActuatorFiredWhileItsJobRunsDecidesAgainAfterwardsAndDoesNothingTwice(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := testApp(t)
		var wanted, is, runs atomic.Int32
		goesOn := make(chan struct{})
		h := a.graph.actuator(a.graph.mcpEndpoint(), does("try"), said.Text{}, pace{}, func(*App) toOutside {
			to := wanted.Load()
			if is.Load() == to {
				return toOutside{}
			}
			return doing(func(context.Context) error { runs.Add(1); <-goesOn; is.Store(to); return nil })
		}, changeTo(a.graph.mcpEndpoint()))
		l := onALoopOfItsOwn(t.Context())
		fires := func(to int32) {
			wanted.Store(to)
			l.Gives(t.Context(), sequencer.Given{To: h})
			synctest.Wait()
		}
		done := func(times int32) {
			t.Helper()
			goesOn <- struct{}{}
			synctest.Wait()
			if runs.Load() != times {
				t.Fatalf("it did its job %d times, not %d", runs.Load(), times)
			}
		}
		fires(1)
		fires(1)
		fires(1)
		done(1)
		fires(2)
		fires(3)
		done(3)
		done(3)
		if is.Load() != 3 {
			t.Fatalf("it's left at %d", is.Load())
		}
	})
}

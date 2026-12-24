package engine

import (
	"context"
	"errors"
	"os"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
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
		"a failure is tried again after its wait, or at the next wake": {pace{retryAfter: 5 * time.Minute}, []step{
			{fails: broke, runs: 1, failed: true}, {after: time.Minute, fails: broke, runs: 2, failed: true}, {after: 4 * time.Minute, fails: broke, runs: 3, failed: true},
			{after: 6 * time.Minute, runs: 5}, {after: time.Hour, runs: 6}}},
		"with no wait of its own, a failure is over until the next wake": {pace{}, []step{
			{fails: broke, runs: 1, failed: true}, {after: time.Hour, runs: 2}}},
		"with nothing left to do, a failure is over": {pace{}, []step{
			{fails: broke, runs: 1, failed: true}, {idle: true, runs: 1}}},
		"a request is acted on once, and its failure stands until the next": {pace{}, []step{
			{request: "first", fails: broke, runs: 1, failed: true}, {request: "first", after: time.Second, runs: 1, failed: true}, {request: "first", after: time.Hour, runs: 1, failed: true},
			{request: "second", runs: 2}, {request: "second", after: time.Hour, runs: 2}}},
		"it acts no oftener than it says": {pace{atMostEvery: time.Second}, []step{
			{runs: 1}, {after: 100 * time.Millisecond, runs: 1}, {after: 100 * time.Millisecond, runs: 1}, {after: time.Second, runs: 2}, {after: time.Minute, runs: 4}}},
		"a wake with nothing to do delays nothing": {pace{atMostEvery: time.Second}, []step{
			{runs: 1}, {after: time.Minute, idle: true, runs: 1}, {after: 100 * time.Millisecond, runs: 2}}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := testApp(t)
				var now atomic.Pointer[step]
				var runs atomic.Int32
				h := a.graph.actuator(a.graph.mcpEndpoint(), does("try"), anyChange, said.Text{}, c.pace, func(*App) task {
					if now.Load().idle {
						return task{}
					}
					return task{request: now.Load().request, do: func(context.Context) error { runs.Add(1); return now.Load().fails }}
				})
				ctx, cancel := context.WithCancel(context.Background())
				d := &dispatch.Dispatcher{Ctx: ctx, Run: func(ctx context.Context, due dispatch.Due) error { return a.graph.runOwn(ctx, h, due) }}
				for i, s := range c.steps {
					time.Sleep(s.after)
					synctest.Wait()
					now.Store(&s)
					d.Submit(ctx, dispatch.Due{Occurrence: occurrence.At(h.Name, occurrence.OnEvent, time.Now()), Staleness: dispatch.NeverStale, Parallel: true})
					synctest.Wait()
					if runs := int(runs.Load()); runs != s.runs {
						t.Errorf("step %d: %d runs, not %d", i, runs, s.runs)
					}
					if h.failed() != s.failed {
						t.Errorf("step %d: failed %v, not %v", i, h.failed(), s.failed)
					}
				}
				cancel()
				d.Wait()
			})
		})
	}
}

func TestAStateFileIsWrittenAtOnceAfterAWakeThatChangedNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := testApp(t)
		writeUntrusted(t, a, "standup", "")
		if err := a.TrustNow("standup"); err != nil {
			t.Fatal(err)
		}
		h, err := a.graph.hookNamed("keep the state file of automation standup")
		if err != nil {
			t.Fatal(err)
		}
		file := a.Layout.StateOf(automationKey + "standup")
		ctx, cancel := context.WithCancel(context.Background())
		d := &dispatch.Dispatcher{Ctx: ctx, Run: func(ctx context.Context, due dispatch.Due) error { return a.graph.runOwn(ctx, h, due) }}
		defer d.Wait()
		defer cancel()
		saved := func() bool {
			d.Submit(ctx, dispatch.Due{Occurrence: occurrence.At(h.Name, occurrence.OnEvent, time.Now()), Staleness: dispatch.NeverStale, Parallel: true})
			synctest.Wait()
			_, err := os.Stat(file)
			return err == nil
		}
		if !saved() || h.LastRun() != nil {
			t.Fatalf("it was as it should be, and yet a run was recorded: %+v", h.LastRun())
		}
		for _, at := range []struct {
			what string
			want bool
		}{{"just after a wake that changed nothing", true}, {"just after it was written", false}} {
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

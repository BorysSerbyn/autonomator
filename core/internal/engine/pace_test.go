package engine

import (
	"context"
	"errors"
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
		asked string
		after time.Duration
		fails error
		runs  int
	}
	for name, c := range map[string]struct {
		pace  pace
		steps []step
	}{
		"what it keeps is tried again after a wait, or once it's asked something else": {pace{retryAfter: 5 * time.Minute}, []step{
			{"open", 0, broke, 1}, {"open", time.Minute, broke, 1}, {"shut", time.Minute, broke, 2}, {"shut", 4 * time.Minute, broke, 2},
			{"shut", time.Minute, nil, 3}, {"shut", 5 * time.Minute, nil, 5}}},
		"what says nothing of what it's asked takes each wake as new": {pace{retryAfter: time.Minute}, []step{
			{"", 0, broke, 1}, {"", time.Second, broke, 2}, {"", time.Minute, nil, 4}}},
		"a request is acted on once": {pace{retryAfter: time.Minute, once: true}, []step{
			{"first", 0, broke, 1}, {"first", time.Second, nil, 1}, {"first", time.Minute, nil, 2}, {"first", time.Hour, nil, 2}, {"second", 0, nil, 3}, {"second", time.Hour, nil, 3}}},
		"it runs no oftener than it says": {pace{atMostEvery: time.Second}, []step{
			{"", 0, nil, 1}, {"", 100 * time.Millisecond, nil, 1}, {"", 100 * time.Millisecond, nil, 1}, {"", time.Second, nil, 2}, {"", time.Minute, nil, 4}}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := testApp(t)
				var now atomic.Pointer[step]
				var runs atomic.Int32
				h := a.graph.actuator(a.graph.mcpEndpoint(), "try", anyChange, said.Text{}, c.pace, func(*App) task {
					return task{asked: now.Load().asked, do: func(context.Context) error { runs.Add(1); return now.Load().fails }}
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
						t.Errorf("step %d, asked %q: %d runs, not %d", i, s.asked, runs, s.runs)
					}
				}
				cancel()
				d.Wait()
			})
		})
	}
}

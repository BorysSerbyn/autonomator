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
		request string
		after   time.Duration
		fails   error
		runs    int
	}
	for name, c := range map[string]struct {
		pace  pace
		steps []step
	}{
		"a failure is tried again after its wait, or at the next wake": {pace{retryAfter: 5 * time.Minute}, []step{
			{"", 0, broke, 1}, {"", time.Minute, broke, 2}, {"", 4 * time.Minute, broke, 3}, {"", 6 * time.Minute, nil, 5}, {"", time.Hour, nil, 6}}},
		"with no wait of its own, a failure is over until the next wake": {pace{}, []step{
			{"", 0, broke, 1}, {"", time.Hour, nil, 2}}},
		"a request is acted on once, whether it worked or not": {pace{}, []step{
			{"first", 0, broke, 1}, {"first", time.Second, nil, 1}, {"second", 0, nil, 2}, {"second", time.Hour, nil, 2}}},
		"it runs no oftener than it says": {pace{atMostEvery: time.Second}, []step{
			{"", 0, nil, 1}, {"", 100 * time.Millisecond, nil, 1}, {"", 100 * time.Millisecond, nil, 1}, {"", time.Second, nil, 2}, {"", time.Minute, nil, 4}}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := testApp(t)
				var now atomic.Pointer[step]
				var runs atomic.Int32
				h := a.graph.actuator(a.graph.mcpEndpoint(), "try", anyChange, said.Text{}, c.pace, func(*App) task {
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
				}
				cancel()
				d.Wait()
			})
		})
	}
}

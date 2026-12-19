package engine

import (
	"context"
	"io"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

const (
	WakeSettle       = 15 * time.Second
	wakesEvery       = time.Second
	watchingForWakes = "watch for wakes"
)

func watchingWakes() streams.Run {
	return ownStream(watchingForWakes, func(ctx context.Context, _ string, w io.Writer) error {
		events := streams.NewEmitter(w)
		return sysenv.Wakes(ctx, wakesEvery, func(asleep time.Duration) error {
			return events.Emit("woke", map[string]string{"asleep": asleep.Round(time.Second).String()})
		})
	})
}

type wakeHeard struct{}

func (wakeHeard) Run(_ context.Context, a *App, d dispatch.Due, note func(runstatus.Run)) {
	started := time.Now()
	var err error
	for _, ev := range d.Occurrence.Observed() {
		logf("the computer woke up (asleep %v)", ev.Data["asleep"])
		err = a.change(&wokeUp{At: ev.At})
	}
	note(taskOutcome(started, time.Now(), err))
}

func (wakeHeard) Missed(*App, dispatch.Due, time.Duration) {}

type wokeUp struct{ At time.Time }

func (c *wokeUp) Apply(g *graph) error {
	g.changeStreamRead(watchingForWakes, func(s *streams.StreamState) { s.LastEventAt = &c.At })
	g.regather.Store(true)
	return nil
}

func (a *App) untilSettled(ctx context.Context, name string) bool {
	if a.graph == nil {
		return true
	}
	woke := a.graph.streamRead(watchingForWakes).LastEventAt
	if woke == nil {
		return true
	}
	left := time.Until(woke.Add(WakeSettle))
	if left <= 0 {
		return true
	}
	logf("%s: waiting %s for the network, as the computer just woke", name, left.Round(time.Second))
	return sysenv.Wait(ctx, left)
}

package engine

import (
	"context"
	"io"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

const (
	WakeSettle       = 15 * time.Second
	wakesEvery       = time.Second
	watchingForWakes = "watch for wakes"
)

func wakes(ctx context.Context, _ string, w io.Writer) error {
	events := streams.NewEmitter(w)
	return sysenv.Wakes(ctx, wakesEvery, func(asleep time.Duration) error {
		return events.Emit("woke", map[string]string{"asleep": asleep.Round(time.Second).String()})
	})
}

func readWakes(_ context.Context, _ *App, by sequencer.Fired) (ownChange[*clockStream], error) {
	var woke *time.Time
	for _, ev := range eachObserved(by) {
		logf("the computer woke up (asleep %v)", ev.Data["asleep"])
		woke = &ev.At
	}
	if woke == nil {
		return nil, nil
	}
	return func(w state.Write, n *clockStream) error {
		return n.woke.Holds(w, *woke)
	}, nil
}

func (a *App) untilSettled(ctx context.Context, name string, waits func()) bool {
	woke := a.graph.clock().woke.Load()
	if woke == nil || time.Since(*woke) >= WakeSettle {
		return true
	}
	left := time.Until(woke.Add(WakeSettle))
	logf("%s: waiting %s for the network, as the computer just woke", name, left.Round(time.Second))
	waits()
	return sysenv.Wait(ctx, left)
}

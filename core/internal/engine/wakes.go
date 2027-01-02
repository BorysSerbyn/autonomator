package engine

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/outside"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

const (
	WakeSettle = 15 * time.Second
	wakesEvery = time.Second

	watchingForWakes outside.Stream[woke] = "watch for wakes"
)

type woke struct {
	at     time.Time
	asleep time.Duration
}

func wakes(ctx context.Context, tell func(woke)) error {
	return sysenv.Wakes(ctx, wakesEvery, func(asleep time.Duration) error {
		tell(woke{time.Now(), asleep})
		return nil
	})
}

func readWakes(_ context.Context, _ *App, by sequencer.Fired) (ownChange[*clockStream], error) {
	each := watchingForWakes.In(by)
	if len(each) == 0 {
		return nil, nil
	}
	for _, is := range each {
		logf("the computer woke up (asleep %v)", is.asleep.Round(time.Second))
	}
	return func(w state.Write, n *clockStream) error {
		return n.woke.Holds(w, each[len(each)-1].at)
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

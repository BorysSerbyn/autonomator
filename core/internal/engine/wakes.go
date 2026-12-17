package engine

import (
	"context"
	"io"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

const (
	WakesCommand = "wakes"
	wakesEvery   = time.Second
)

func PrintWakes(ctx context.Context, w io.Writer) error {
	events := streams.NewEmitter(w)
	return sysenv.Wakes(ctx, wakesEvery, func(asleep time.Duration) error {
		return events.Emit("woke", map[string]string{"asleep": asleep.Round(time.Second).String()})
	})
}

func watchingWakes(l Layout) streams.Run { return ownStream(l, "watch for wakes", WakesCommand) }

func catchingUpAfterWaking(wakes streams.Run) *Hook {
	return newHook("catch up after waking", Trigger{On: &hooks.On{Stream: wakes.Stream.Name}, Trigger: occurrence.Trigger{Staleness: dispatch.NeverStale, Batch: true}}, wakeHeard{}, false)
}

type wakeHeard struct{}

func (wakeHeard) Run(_ context.Context, a *App, d dispatch.Due, _ func(runstatus.Run)) *runstatus.Run {
	started := time.Now()
	var err error
	for _, ev := range d.Occurrence.Observed() {
		logf("the computer woke up (asleep %v)", ev.Data["asleep"])
		err = a.change(&wokeUp{At: ev.At})
	}
	if a.gatherNow != nil {
		a.gatherNow()
	}
	return new(runOutcome(started, time.Now(), nil, err))
}

func (wakeHeard) Missed(*App, dispatch.Due, time.Duration) {}

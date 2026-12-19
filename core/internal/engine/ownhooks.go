package engine

import (
	"context"
	"io"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/watch"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

const choresEvery = 30 * time.Second

type task func(ctx context.Context, a *App) error

func (t task) Run(ctx context.Context, a *App, _ dispatch.Due, note func(runstatus.Run)) {
	started := time.Now()
	err := t(ctx, a)
	note(runOutcome(started, time.Now(), nil, err))
}

func (task) Missed(*App, dispatch.Due, time.Duration) {}

func every(name string, d time.Duration, action Runner) *Hook {
	return newHook(name, Trigger{Trigger: occurrence.Trigger{Schedule: occurrence.Schedule("@every " + d.String()), Staleness: d, Batch: true}}, action, false)
}

func ownStream(name string, lines streams.Lines) streams.Run {
	return streams.Run{Stream: streams.Stream{Name: name, Mode: streams.ModeLive, LineCap: serve.MaxMessage, Lines: lines}}
}

func watching(paths ...string) streams.Lines {
	return func(ctx context.Context, _ string, w io.Writer) error { return watch.Print(ctx, w, paths, watch.Every) }
}

func (g *graph) ownStreams() []streams.Run {
	out := slices.Clone(g.top().streams)
	for _, n := range installed[*remoteNode](g) {
		out = append(out, n.stream)
	}
	return out
}

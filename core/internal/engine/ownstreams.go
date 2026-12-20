package engine

import (
	"context"
	"io"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/appevents"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/watch"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

func (g *graph) telling(lines streams.Lines) *graph {
	told := appevents.Stream
	told.Open = streams.Reading(lines)
	g.ownRuns = append(g.ownRuns, streams.Run{Stream: told})
	return g
}

func ownStream(name string, lines streams.Lines) streams.Run {
	return streams.Run{Stream: streams.Stream{Name: name, Mode: streams.ModeLive, LineCap: serve.MaxMessage, NeverRepeats: true, Open: streams.Reading(lines)}}
}

func watching(paths ...string) streams.Lines {
	return func(ctx context.Context, _ string, w io.Writer) error { return watch.Print(ctx, w, paths, watch.Every) }
}

func watchingInstallations(l Layout) streams.Run {
	paths := []string{l.Config(), l.Plugins()}
	for _, s := range stores {
		paths = append(paths, s.folder(l))
	}
	return ownStream("watch the installations", watching(paths...))
}

func (g *graph) ownStreams() []streams.Run {
	out := slices.DeleteFunc(slices.Clone(g.ownRuns), func(r streams.Run) bool { return Streams.Exists(g.app, r.Stream.Name) })
	if r, ok := g.pinging(); ok {
		out = append(out, r)
	}
	for _, n := range installed[*remoteNode](g) {
		out = append(out, n.stream)
	}
	return out
}

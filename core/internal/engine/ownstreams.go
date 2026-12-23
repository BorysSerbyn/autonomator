package engine

import (
	"context"
	"io"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/appevents"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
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
	return streams.Run{Stream: streams.Stream{Name: name, Mode: streams.ModeLive, LineCap: serve.MaxMessage, Open: streams.Reading(lines)}}
}

func watching(paths ...string) streams.Lines {
	return func(ctx context.Context, _ string, w io.Writer) error { return watch.Print(ctx, w, paths, watch.Every) }
}

const watchingMyFiles = "watch the installations"

var myFiles = wake{Trigger{Stream: watchingMyFiles}, In{State: true}}

func watchMyFiles(l Layout) streams.Lines {
	paths := []string{l.Config()}
	for _, s := range stores {
		paths = append(paths, s.folder(l))
	}
	return watching(paths...)
}

type streamed interface {
	statustree.Node
	follow() streams.Run
}

func (g *graph) ownStreams() []streams.Run {
	out := slices.DeleteFunc(slices.Clone(g.ownRuns), func(r streams.Run) bool { return g.at(Streams, r.Stream.Name) != nil })
	if r, ok := g.pinging(); ok {
		out = append(out, r)
	}
	for _, n := range installed[streamed](g) {
		out = append(out, n.follow())
	}
	return out
}

func (g *graph) readingHooks() []*Hook {
	var out []*Hook
	for _, h := range g.ownHooks() {
		if h.flow.In.Outside || h.Trigger() == myFiles.Trigger {
			out = append(out, h)
		}
	}
	return out
}

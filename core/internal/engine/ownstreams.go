package engine

import (
	"context"
	"io"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/appevents"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/watch"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

func (g *graph) stream(of thing, name string, from source) {
	b, logs := builtIn(name)
	if !logs {
		b = builtInStream{streams.Stream{Name: name, Mode: streams.ModeLive, LineCap: serve.MaxMessage}, name}
	}
	s := &heldStream{stateAndLog: stateAndLog{inMemory: !logs}, Stream: b.Stream, doing: b.doing, from: from}
	of.holds(s)
	if logs {
		g.controller(of, does("prune the log of "+name).shortly("prune its log"), every(time.Hour), pruneLog(of, func(of thing) *stateAndLog { return heldBy(of, name) }))
	}
}

func heldBy(of thing, stream string) *stateAndLog {
	for _, s := range of.streamsHeld() {
		if s.Name == stream {
			return &s.stateAndLog
		}
	}
	return &stateAndLog{}
}

func always(lines streams.Lines) source {
	return func() (streams.Lines, string, bool) { return lines, "", true }
}

func (g *graph) onceJudged(lines func(judgements) streams.Lines) source {
	return func() (streams.Lines, string, bool) {
		if g.judged == nil {
			return nil, "", false
		}
		return lines(g.judged), "", true
	}
}

func watching(paths ...string) streams.Lines {
	return func(ctx context.Context, _ string, w io.Writer) error { return watch.Print(ctx, w, paths, watch.Every) }
}

const watchingMyFiles = "watch the installations"

var myFiles = wake{Trigger: Trigger{Stream: watchingMyFiles}, by: runstatus.Waker{Stream: watchingMyFiles}, reads: In{State: true}}

func watchMyFiles(l Layout) streams.Lines {
	paths := []string{l.Config()}
	for _, s := range stores {
		paths = append(paths, s.folder(l))
	}
	return watching(paths...)
}

type appStream struct {
	leafOfTheApp
	elements
	name  string
	lines func(judgements) streams.Lines
}

func (n *appStream) Name() string              { return n.name }
func (n *appStream) Key() string               { return streamKey + n.Name() }
func (*appStream) Verdict() statustree.Verdict { return statustree.JudgesNothing }

func (g *graph) announcements() []statustree.Node {
	streamsOfMine := g.dataFolder().onDisk().things[Streams.Name()]
	return slices.DeleteFunc([]statustree.Node{
		&appStream{name: appevents.Stream.Name, lines: func(j judgements) streams.Lines { return j.appEventLines }},
		&appStream{name: watchingTheStatus, lines: func(j judgements) streams.Lines { return j.statusLines }},
	}, func(n statustree.Node) bool { return streamsOfMine[n.Name()] != "" })
}

func (g *graph) ownStreams() (runs []streams.Run, stopped []Mutation) {
	for _, n := range installed[thing](g) {
		for _, s := range n.streamsHeld() {
			if r, needed := s.needed(); needed {
				runs = append(runs, r)
			} else if s.log() != (streams.Log{}) {
				stopped = append(stopped, &streamStopped{of: n, stream: s})
			}
		}
	}
	return runs, stopped
}

func (g *graph) readingHooks() []*Hook {
	var out []*Hook
	for _, h := range g.ownHooks() {
		if h.flow.In.Outside && h.inForce() || h == g.dataFolder().looker {
			out = append(out, h)
		}
	}
	return out
}

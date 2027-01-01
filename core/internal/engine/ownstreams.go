package engine

import (
	"context"
	"io"
	"reflect"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/watch"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

func (g *graph) stream(of thing, name string, from source) *heldStream {
	b, logs := builtIn(name)
	if !logs {
		b = builtInStream{streams.Stream{Name: name, Mode: streams.ModeLive, LineCap: serve.MaxMessage}, name}
		if slices.Contains([]string{theClock, itsTime, eachSecond}, name) {
			b.doing = "tell the time"
		}
	}
	s := &heldStream{stateAndLog: stateAndLog{inMemory: !logs}, Stream: b.Stream, doing: b.doing, from: from, goal: streamGoal{stream: name}}
	called := "it"
	if len(of.tendedBy().streams) > 0 {
		called = name
	}
	of.tendedBy().streams = append(of.tendedBy().streams, s)
	g.holdsState(reflect.ValueOf(s).Elem(), of.Key(), name)
	g.runs(of, called, does("start and stop "+name+" of "+calledByKey(of.Key())).shortly("start and stop "+called), func(of thing) *streamGoal { return &heldBy(of, name).goal }, evaluating.Of1(from.of, byItself), s.opens)
	if logs {
		g.prunes(of, does("prune the log of "+name).shortly("prune its log"), pruneLog(of, func(of thing) *stateAndLog { return &heldBy(of, name).stateAndLog }))
		g.letsGoOfWhatEnded(of, name, func(of thing) *stateAndLog { return &heldBy(of, name).stateAndLog })
	}
	return s
}

func heldBy(of thing, stream string) *heldStream {
	for _, s := range of.tendedBy().streams {
		if s.Name == stream {
			return s
		}
	}
	return &heldStream{}
}

func always(lines streams.Lines) source {
	return reads(evaluating.Fixed(true), func(bool) streams.Lines { return lines })
}

func (g *graph) whileHeard(of thing, stream string, lines streams.Lines) source {
	return reads(evaluating.State(partOf(of.Key(), itsListeners), func() bool { return len(g.sequencer.WhoHears(stream)) > 0 }), func(bool) streams.Lines { return lines })
}

func watching(paths func() []string) streams.Lines {
	return func(ctx context.Context, _ string, w io.Writer) error { return watch.Print(ctx, w, paths, watch.Every) }
}

func watchMyFiles(l Layout) streams.Lines {
	return watching(func() []string {
		paths := []string{l.Config()}
		for _, s := range fileStores {
			paths = append(paths, s.watched(l)...)
		}
		return paths
	})
}

package engine

import (
	"context"
	"io"
	"reflect"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/watch"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

func (g *graph) stream(of thing, name string, from source) *heldStream {
	b, logs := builtIn(name)
	if !logs {
		b = builtInStream{streams.Stream{Name: name, Mode: streams.ModeLive, LineCap: serve.MaxMessage}, name}
		if name == theClock {
			b.doing = "tell the time"
		}
	}
	s := &heldStream{stateAndLog: stateAndLog{inMemory: !logs}, Stream: b.Stream, doing: b.doing, from: from, goal: streamGoal{stream: name}}
	called := "it"
	if len(of.tendedBy().streams) > 0 {
		called = name
	}
	of.tendedBy().streams = append(of.tendedBy().streams, s)
	g.eachValueSays(reflect.ValueOf(s).Elem(), of.Key(), name)
	g.runs(of, called, does("start and stop "+name+" of "+calledByKey(of.Key())).shortly("start and stop "+called), &s.goal, evaluating.Of1(from, s.toRun))
	if logs {
		g.prunes(of, does("prune the log of "+name).shortly("prune its log"), pruneLog(of, func(of thing) *stateAndLog { return heldBy(of, name) }))
		g.letsGoOfWhatEnded(of, name, func(of thing) *stateAndLog { return heldBy(of, name) })
	}
	return s
}

func heldBy(of thing, stream string) *stateAndLog {
	for _, s := range of.tendedBy().streams {
		if s.Name == stream {
			return &s.stateAndLog
		}
	}
	return &stateAndLog{}
}

func always(lines streams.Lines) source {
	return evaluating.Fixed(whatItReads{lines: lines, needed: true})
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

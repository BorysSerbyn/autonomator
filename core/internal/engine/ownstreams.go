package engine

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/outside"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/watch"
)

func (g *graph) stream[E any](of thing, stream outside.Stream[E], from source[E]) *heldStream {
	name := string(stream)
	s := &heldStream{name: name, doing: name, from: from.of, opens: from.opens(stream)}
	g.holdsStream(of, s)
	return s
}

func (g *graph) loggedStream(of thing, name string, from source[streams.Read]) *heldStream {
	b, _ := builtIn(name)
	s := &heldStream{name: name, doing: b.doing, from: from.of, opens: from.opens(outside.Stream[streams.Read](name))}
	s.opensLog(g, name)
	g.holdsStream(of, s)
	g.prunes(of, does("prune the log of "+name).shortly("prune its log"), pruneLog(of, func(of thing) *stateAndLog { return &heldBy(of, name).stateAndLog }))
	return s
}

func (g *graph) holdsStream(of thing, s *heldStream) {
	name, called := s.name, "it"
	s.goal.stream = name
	if len(of.tendedBy().streams) > 0 {
		called = name
	}
	of.tendedBy().streams = append(of.tendedBy().streams, s)
	g.state.Keeps(s, of.Key(), whatTheStreamSays(name))
	g.runs(of, called, does("start and stop "+name+" of "+calledByKey(of.Key())).shortly("start and stop "+called), func(of thing) *streamGoal { return &heldBy(of, name).goal }, evaluating.Of1(s.from, byItself), s.opens)
}

func whatTheStreamSays(stream string) string { return "what the stream " + stream + " says" }

func heldBy(of thing, stream string) *heldStream {
	for _, s := range of.tendedBy().streams {
		if s.name == stream {
			return s
		}
	}
	return &heldStream{}
}

func watching(paths func() []string) outside.Bringing[watch.Changed] {
	return func(ctx context.Context, tell func(watch.Changed)) error {
		return watch.Files(ctx, paths, watch.Every, tell)
	}
}

func watchMyFiles(l Layout) outside.Bringing[watch.Changed] {
	return watching(func() []string {
		paths := []string{l.Config()}
		for _, s := range fileStores {
			paths = append(paths, s.watched(l)...)
		}
		return paths
	})
}

package engine

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/watch"
)

func (g *graph) stream[E any](of thing, stream looper.Stream[E], from source[E]) *heldStream {
	name := string(stream)
	s := &heldStream{name: name, doing: name}
	holdsStream(of, s, stream, from)
	return s
}

func (g *graph) loggedStream(of thing, name string, from source[streams.Read]) *heldStream {
	b, _ := builtIn(name)
	s := &heldStream{name: name, doing: b.doing}
	s.opensLog(g, name)
	holdsStream(of, s, looper.Stream[streams.Read](name), from.givesWay(g.installedStream(name)))
	g.prunes(of, looper.Does("prune the log of "+name).Shortly("prune its log"), pruneLog(of, func(of thing) *stateAndLog { return &heldBy(of, name).stateAndLog }))
	return s
}

func (g *graph) installedStream(name string) evaluating.Input[bool] {
	return evaluating.State(looper.PartOf(theAppsKey, looper.WhatExists), func() bool { return g.keptIn(Streams, name) != nil })
}

func holdsStream[E any](of thing, s *heldStream, stream looper.Stream[E], from source[E]) {
	name, called := s.name, "it"
	if len(of.tendedBy().streams) > 0 {
		called = name
	}
	of.tendedBy().streams = append(of.tendedBy().streams, s)
	of.tendedBy().Keeps(s, whatTheStreamSays(name))
	runs(of, name, called, looper.Does("start and stop "+name+" of "+calledByKey(of.Key())).Shortly("start and stop "+called), evaluating.Of1(from.of, byItself), from.opens(stream))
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

func watching(paths func() []string) looper.Bringing[watch.Changed] {
	return func(ctx context.Context, tell func(watch.Changed)) error {
		return watch.Files(ctx, paths, watch.Every, tell)
	}
}

func watchMyFiles(l Layout) looper.Bringing[watch.Changed] {
	return watching(func() []string {
		paths := []string{l.Config()}
		for _, s := range fileStores {
			paths = append(paths, s.watched(l)...)
		}
		return paths
	})
}

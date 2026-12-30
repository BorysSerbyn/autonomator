package engine

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func (g *graph) startsAndStops(of thing, name string, wanted func() (streams.Run, bool)) acting {
	return func(*App) toOutside {
		r := g.runner.Load()
		if is, _ := g.streamCalled(name); r == nil || is != of {
			return toOutside{}
		}
		run, wants := wanted()
		key, runs := r.Running(name)
		switch {
		case wants && (!runs || key != run.Key):
			return doing(func(context.Context) error { r.Start(run); return nil })
		case !wants && runs:
			return doing(func(context.Context) error { r.End(name); return nil })
		}
		return toOutside{}
	}
}

func (g *graph) stopStreamsOfWhatsGone(*App) toOutside {
	r := g.runner.Load()
	if r == nil {
		return toOutside{}
	}
	gone := slices.DeleteFunc(r.Names(), func(name string) bool { of, _ := g.streamCalled(name); return of != nil })
	if len(gone) == 0 {
		return toOutside{}
	}
	return doing(func(context.Context) error {
		for _, name := range gone {
			r.End(name)
		}
		return nil
	})
}

func (g *graph) runStreams(ctx context.Context, r *streams.Runner) error {
	g.runner.Store(r)
	var starters []Hook
	for n := range all[thing](g) {
		starters = append(starters, n.tendedBy().starters...)
	}
	return g.run(ctx, starters...)
}

func (s *Stream) toRun() (streams.Run, bool) {
	def := s.definition.Load()
	if def == nil || !s.reviewOf(def).Trusted || !slices.ContainsFunc(s.listeners(), ready) || s.appHeldClosed() != "" || s.g.needsTakenIn(s) != nil || len(statustree.WhatStops(statusNow(s))) > 0 {
		return streams.Run{}, false
	}
	b, _ := json.Marshal(def.Approval)
	return streams.Run{Stream: def.Stream(s.g.app.openProgram(def)), Key: string(b) + def.Mode}, true
}

func ready(n statustree.Node) bool {
	x, is := n.(*automation)
	return is && x.assess().standing() == occurrence.Ready
}

func (s *Stream) whatItRunsOn() []statustree.Node { return append(s.listeners(), s) }

func changeBelow(of thing, tops func() []statustree.Node) fromStateChange {
	return whateverChanges(of, func(part string) bool {
		return slices.ContainsFunc(tops(), func(n statustree.Node) bool { return reliesOn(n, part) })
	})
}

func whateverChanges(shownOn thing, brings func(part string) bool) fromStateChange {
	t := anyThing(brings)
	t.of = shownOn.Key()
	return t
}

func reliesOn(n statustree.Node, part string) bool {
	return n.Key() == part || slices.ContainsFunc(nodesBelow(n), func(b statustree.Node) bool { return reliesOn(b, part) })
}

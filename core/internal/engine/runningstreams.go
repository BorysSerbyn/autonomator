package engine

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func (g *graph) startsAndStops(of thing, name string, wanted func() (streams.Run, bool)) acting {
	return func(*App) toOutside {
		r := g.theApp().runner.Load()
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
	r := g.theApp().runner.Load()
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
	return g.writer.applyAndAwait(ctx, &changeOf[*appNode]{g.theApp(), func(n *appNode) error { return n.runner.holds(streamsRunner{r}) }})
}

type streamsRunner struct{ *streams.Runner }

func (r streamsRunner) Same(as streamsRunner) bool { return r.Runner == as.Runner }

const whatRunsTheStreams = "what runs the streams"

type runsTheStreams struct{ namedValue[streamsRunner] }

func (*runsTheStreams) name() string { return whatRunsTheStreams }

var theStreamsCanRun = fromStateChange{part: partOf(theAppsKey, whatRunsTheStreams)}

func (s *Stream) toRun() (streams.Run, bool) {
	def := s.definition.Load()
	if def == nil || !s.reviewOf(def).Trusted || !slices.ContainsFunc(s.g.listenersTo(s.name), listens) || s.appHeldClosed() != "" || s.g.needsTakenIn(s) != nil || s.unusable() != nil || statustree.DeepestRed(statusesBelow(s)...) != nil {
		return streams.Run{}, false
	}
	b, _ := json.Marshal(def.Approval)
	return streams.Run{Stream: def.Stream(s.g.app.openProgram(def)), Key: string(b) + def.Mode}, true
}

func listens(n statustree.Node) bool {
	x, is := n.(*automation)
	return is && x.listens()
}

func (s *Stream) whatItRunsOn() []statustree.Node { return append(s.g.listenersTo(s.name), s) }

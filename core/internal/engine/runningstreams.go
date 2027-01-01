package engine

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type toRun struct {
	streams.Run
	needed bool
}

func (r toRun) Same(as toRun) bool { return r.needed == as.needed && r.Key == as.Key }

type streamGoal struct {
	namedValue[toRun]
	stream string
}

func (s *streamGoal) name() string { return "whether " + s.stream + " should run" }

func (g *graph) runs(of thing, called string, d deed, goal *streamGoal, should evaluating.Input[toRun]) {
	once := evaluating.Of2(should, &g.theApp().runner, func(is toRun, on *streamsRunner) toRun {
		if on == nil {
			return toRun{}
		}
		return is
	})
	g.actuator(of, d, said.Text{}, pace{}, g.startsAndStops(of, goal), g.goalOf(of, "whether "+called+" should run", once, &goal.namedValue))
}

func (g *graph) startsAndStops(of thing, goal *streamGoal) acting {
	return func(*App) toOutside {
		r, should := g.theApp().runner.Load(), goal.Load()
		if is, _ := g.streamCalled(goal.stream); r == nil || should == nil || is != of {
			return toOutside{}
		}
		key, runs := r.Running(goal.stream)
		switch {
		case should.needed && (!runs || key != should.Key):
			return doing(func(context.Context) error { r.Start(should.Run); return nil })
		case !should.needed && runs:
			return doing(func(context.Context) error { r.End(goal.stream); return nil })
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

func (s *Stream) shouldRun() evaluating.Input[toRun] {
	usable := evaluating.Of3(s.file, &s.unmoved, &s.paused, func(file fileSays[streamDefinition], unmoved *json.RawMessage, paused *pause) *streamDefinition {
		if s.unusableWith(file, unmoved, paused) != nil {
			return nil
		}
		return file.def
	})
	return evaluating.Of4(usable, s.status, needsOfIts(s), s.g.whoListens(s, s.name, func(n *automation) evaluating.Input[bool] { return evaluating.Of1(n.set, automationSet.listens) }),
		func(def *streamDefinition, is *statustree.Status, needs []dependsOn, listens []bool) toRun {
			if def == nil || !slices.Contains(listens, true) || heldClosed(needs) != "" || !allTakenIn(s.needsOf(def), is.Below) || statustree.DeepestRed(is.Below...) != nil {
				return toRun{}
			}
			b, _ := json.Marshal(def.Approval)
			return toRun{streams.Run{Stream: def.Stream(s.g.app.openProgram(def)), Key: string(b) + def.Mode}, true}
		})
}

func allTakenIn(needed Dependencies, below []*statustree.Status) bool {
	return statustree.TakenIn(below...) && !slices.ContainsFunc(needed, func(d desired.Line) bool {
		return !slices.ContainsFunc(below, func(is *statustree.Status) bool { return is.Of.Key() == d.To })
	})
}

func (g *graph) whoListens[V any](to thing, stream string, each func(n *automation) evaluating.Input[V]) evaluating.Input[[]V] {
	return evaluating.Each(evaluating.State(partOf(to.Key(), itsListeners), func() []statustree.Node { return g.listenersTo(stream) }), func(listen []statustree.Node) (all []evaluating.Input[V]) {
		for _, n := range listen {
			if x, is := n.(*automation); is {
				all = append(all, each(x))
			}
		}
		return all
	})
}

package engine

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/outside"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func byItself(of any) toRun { return toRun{of: of, key: of} }

func (g *graph) runs[N thing](of N, called string, d deed, goal func(N) *streamGoal, should evaluating.Input[toRun], opens opening) {
	once := evaluating.Of2(should, &g.theApp().runner, func(is toRun, by *streamsRunner) toRun {
		if by != nil {
			is.by = by.Runner
		}
		return is
	})
	g.goalOf(of, "whether "+called+" should run", once, func(n N) *state.NamedValue[toRun] { return &goal(n).NamedValue })
	g.actuator(of, d, said.Text{}, pace{}, g.startsAndStops(of, goal(of), opens), changeToWhatIts(of, goal(of)))
}

func (g *graph) startsAndStops(of thing, goal *streamGoal, opens opening) acting {
	return func(*App) toOutside {
		should := goal.Load()
		if is, _ := g.streamCalled(goal.stream); should == nil || should.by == nil || is != of {
			return toOutside{}
		}
		r := should.by
		key, runs := r.Running(goal.stream)
		switch {
		case should.isLive() && (!runs || key != should.key):
			return doing(func(context.Context) error {
				r.Start(outside.Run{Stream: goal.stream, Key: should.key, Open: opens(should.of)})
				return nil
			})
		case !should.isLive() && runs:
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

func (g *graph) runStreams(ctx context.Context, r *outside.Runner) error {
	return g.appliesAndSettles(ctx, &changeOf[*appNode]{g.theApp(), func(w state.Write, n *appNode) error { return n.runner.Holds(w, streamsRunner{r}) }})
}

func (s *Stream) shouldRun() evaluating.Input[toRun] {
	usable := evaluating.Of3(s.file, &s.unmoved, &s.paused, func(file fileSays[streamDefinition], unmoved *json.RawMessage, paused *pause) *streamDefinition {
		if s.unusableWith(file, unmoved, paused) != nil {
			return nil
		}
		return file.def
	})
	return evaluating.Of4(usable, s.status, needsOfIts(s), s.whoListensNow(),
		func(def *streamDefinition, is *statustree.Status, needs []dependsOn, listens []bool) toRun {
			if def == nil || !slices.Contains(listens, true) || heldClosed(needs) != "" || !allTakenIn(s.needsOf(def), is.Below) || statustree.DeepestRed(is.Below...) != nil {
				return toRun{}
			}
			b, _ := json.Marshal(def.Approval)
			return toRun{of: def, key: string(b) + def.Mode, polled: def.Mode == streams.ModePoll}
		})
}

func (s *Stream) whoListensNow() evaluating.Input[[]bool] {
	return s.g.whoListens(s, s.name, func(n *automation) evaluating.Input[bool] { return evaluating.Of1(n.set, automationSet.listens) })
}

func (s *Stream) program(of any) streams.Stream {
	def := of.(*streamDefinition)
	return def.Stream(s.g.app.openProgram(def))
}

func (s *Stream) opens(of any) func() (outside.Source, error) {
	is := s.program(of)
	return func() (outside.Source, error) {
		lines, err := is.Open()
		return outside.Stream[streams.Read](s.name).From(func(ctx context.Context, tell func(streams.Read)) error {
			return is.Live(ctx, lines, s.readsFrom(), tell, logf)
		}), err
	}
}

func allTakenIn(needed Dependencies, below []*statustree.Status) bool {
	return statustree.TakenIn(below...) && !slices.ContainsFunc(needed, func(d desired.Line) bool {
		return !slices.ContainsFunc(below, func(is *statustree.Status) bool { return is.Of.Key() == d.To })
	})
}

func (g *graph) whoListens[V any](to thing, stream string, each func(n *automation) evaluating.Input[V]) evaluating.Input[[]V] {
	return evaluating.Each(evaluating.State(state.PartOf(to.Key(), itsListeners), func() []statustree.Node { return g.listenersTo(stream) }), func(listen []statustree.Node) (all []evaluating.Input[V]) {
		for _, n := range listen {
			if x, is := n.(*automation); is {
				all = append(all, each(x))
			}
		}
		return all
	})
}

package engine

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func byItself(of any) looper.ToRun { return looper.ToRun{Of: of, Key: of} }

func runs(of thing, stream, called string, d looper.Deed, should evaluating.Input[looper.ToRun], opens func(of any) func() (looper.Source, error)) *looper.Running {
	return looper.Runs(of, stream, goal(of, "whether "+called+" should run"), d, should, opens)
}

func goal(of thing, what string) looper.Goal {
	return looper.Goal{What: what, Decides: looper.Does("decide for " + calledByKey(of.Key()) + " " + what).Shortly("decide " + what)}
}

func (g *graph) runStreams(ctx context.Context, r *looper.Runner) error {
	return g.appliesAndSettles(ctx, runBy{r})
}

type runBy struct{ *looper.Runner }

func (by runBy) apply(w looper.Write, g *graph) error {
	g.RunsStreams(w, by.Runner)
	return nil
}

func (s *Stream) shouldRun() evaluating.Input[looper.ToRun] {
	usable := evaluating.Of3(s.file, &s.unmoved, &s.paused, func(file fileSays[streamDefinition], unmoved *json.RawMessage, paused *pause) *streamDefinition {
		if s.unusableWith(file, unmoved, paused) != nil {
			return nil
		}
		return file.def
	})
	return evaluating.Of4(usable, s.status, needsOfIts(s), s.whoListensNow(),
		func(def *streamDefinition, is *statustree.Status, needs []dependsOn, listens []bool) looper.ToRun {
			if def == nil || !slices.Contains(listens, true) || heldClosed(needs) != "" || !allTakenIn(s.needsOf(def), is.Below) || statustree.DeepestRed(is.Below...) != nil {
				return looper.ToRun{}
			}
			b, _ := json.Marshal(def.Approval)
			return looper.ToRun{Of: def, Key: string(b) + def.Mode, Polled: def.Mode == streams.ModePoll}
		})
}

func (s *Stream) whoListensNow() evaluating.Input[[]bool] {
	return s.g.whoListens(s, s.name, func(n *automation) evaluating.Input[bool] { return evaluating.Of1(n.set, automationSet.listens) })
}

func (s *Stream) program(of any) streams.Stream {
	def := of.(*streamDefinition)
	return def.Stream(s.g.app.openProgram(def))
}

func (s *Stream) opens(of any) func() (looper.Source, error) {
	is := s.program(of)
	return func() (looper.Source, error) {
		lines, err := is.Open()
		return looper.Stream[streams.Read](s.name).From(func(ctx context.Context, tell func(streams.Read)) error {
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
	return evaluating.Each(evaluating.State(looper.PartOf(to.Key(), looper.WhoListensToIt), func() []looper.Thing { return g.WhoListensTo(stream) }), func(listen []looper.Thing) (all []evaluating.Input[V]) {
		for _, n := range listen {
			if x, is := n.(*automation); is {
				all = append(all, each(x))
			}
		}
		return all
	})
}

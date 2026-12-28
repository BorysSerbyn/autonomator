package engine

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

const theOutput = "output"

func (g *graph) evaluator[V any](of thing, name string, works evaluating.Function[V]) *evaluating.Output[V] {
	out := evaluating.NewOutput(partOf(of.Key(), name), works)
	f := &Evaluator{keptRuns: keptRuns{hook: out.Name()}, g: g, turn: dispatch.Showing, triggers: inputsOf(out)}
	f.due = func(occurrence.Observed) (dispatch.Job, bool) {
		return dispatch.Job{Why: occurrence.Of(f.hook, occurrence.OnEvent)}, true
	}
	way := func(occurrence.Actual) dispatch.Way {
		return dispatch.Way{Turn: f.turn, Step: out.Wired().Step, Merges: true}
	}
	f.sealing(way, func(_ context.Context, _ *App, j dispatch.Job) (is toWhoListens, err error) {
		g.writer.betweenChanges(func() {
			if g.disp.HasToWait(way(j.Why)) {
				g.disp.Take(dispatch.Job{Why: occurrence.Of(f.hook, occurrence.OnEvent)})
				return
			}
			to, moved, failed := out.WorksOut()
			if err = failed; err != nil {
				logf("%s can't be worked out: %v", out.Name(), err)
			}
			if moved {
				is = toWhoListens{out.Wired().HeardBy, putOut(out.Name(), to)}
			}
		})
		return is, err
	})
	of.tendedBy().evaluates(evaluates{f, out})
	return out
}

type inputs struct{ of func() []evaluating.Trigger }

func inputsOf(out evaluating.Heard) evaluating.Input[[]fromInput] { return inputs{out.Inputs} }

func (in inputs) Triggers() []evaluating.Trigger { return in.of() }

func (in inputs) Given(*evaluating.Look) (on []fromInput, known bool) {
	for _, t := range in.of() {
		on = append(on, fromInput{Trigger: t})
	}
	return on, true
}

func putOut[V any](name string, is evaluating.Moved[V]) occurrence.Observed {
	return occurrence.Observed{ID: is.At.Format(time.RFC3339Nano), At: is.At, Stream: name, Data: map[string]any{theOutput: is}}
}

func outputsIn[V any](j dispatch.Job) (all []evaluating.Moved[V]) {
	for _, ev := range j.Why.Observed() {
		if is, of := ev.Data[theOutput].(evaluating.Moved[V]); of && !is.Gone {
			all = append(all, is)
		}
	}
	return all
}

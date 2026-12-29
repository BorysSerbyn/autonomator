package engine

import (
	"context"
	"fmt"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/passing"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const theOutput = "output"

func (g *graph) evaluator[V any](of thing, name string, works evaluating.Function[V]) *evaluating.Output[V] {
	out := evaluating.NewOutput(partOf(of.Key(), name), works)
	f := &Evaluator{keptRuns: keptRuns{hook: out.Name()}, g: g, turn: dispatch.Showing, triggers: inputsOf(works)}
	f.due = func(occurrence.Observed) (dispatch.Job, bool) {
		return dispatch.Job{Why: occurrence.Of(f.hook, occurrence.OnEvent)}, true
	}
	f.sealing(func(occurrence.Actual) dispatch.Way {
		return dispatch.Way{Turn: f.turn, Step: out.Wired().Step, Merges: true}
	}, func(ctx context.Context, _ *App, _ dispatch.Job) (is toWhoListens, err error) {
		g.writer.betweenChanges(func() {
			if g.disp.HasToWaitAfterAll(ctx) {
				return
			}
			to, moved, failed := out.WorksOut()
			if err = failed; err != nil {
				logf("%s can't be worked out: %v", out.Name(), err)
			}
			g.onTheirWay.Through(passing.Ran{Evaluator: out.Name(), At: time.Now(), Moved: moved, Health: healthOf(to.Is)})
			if moved {
				is = toWhoListens{out.Wired().HeardBy, putOut(out.Name(), to)}
			}
		})
		return is, err
	})
	of.tendedBy().evaluates(evaluates{f, out, func() runstatus.Health {
		last, _, _ := out.Last()
		return healthOf(last)
	}})
	return out
}

func healthOf[V any](is V) runstatus.Health {
	if of, has := any(is).(interface{ Health() runstatus.Health }); has {
		return of.Health()
	}
	return ""
}

func outputNow[V any](g *graph, out *evaluating.Output[V]) (is V, err error) {
	defer func() {
		if failed := recover(); failed != nil {
			err = fmt.Errorf("%s can't be worked out: %v", out.Name(), failed)
		}
	}()
	g.writer.betweenChanges(func() { is = evaluating.Now(out) })
	return is, nil
}

type inputs struct {
	of interface{ Triggers() []evaluating.Trigger }
}

func inputsOf[V any](works evaluating.Function[V]) evaluating.Input[[]fromInput] {
	return inputs{works}
}

func (in inputs) Triggers() []evaluating.Trigger { return in.of.Triggers() }

func (in inputs) Given(*evaluating.Look) (once []fromInput, known bool) {
	seen := map[evaluating.Trigger]bool{}
	for _, t := range in.Triggers() {
		if !seen[t] {
			seen[t] = true
			once = append(once, fromInput{Trigger: t})
		}
	}
	return once, true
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

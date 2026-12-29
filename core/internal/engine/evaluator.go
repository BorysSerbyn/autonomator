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

const (
	theOutput  = "output"
	theCauses  = "causes"
	theirSoFar = "their changes so far"
)

func causesOf(ev occurrence.Observed) []dispatch.Cause {
	causes, _ := ev.Data[theCauses].([]dispatch.Cause)
	return causes
}

func changesOf(causes []dispatch.Cause) []*passing.Change {
	changes := make([]*passing.Change, len(causes))
	for i, c := range causes {
		changes[i] = c.Is().(*passing.Change)
	}
	return changes
}

func changesSoFar(ev occurrence.Observed) []passing.Change {
	changes, _ := ev.Data[theirSoFar].([]passing.Change)
	return changes
}

func (g *graph) evaluator[V any](of thing, name string, works evaluating.Function[V]) *evaluating.Output[V] {
	out := evaluating.NewOutput(partOf(of.Key(), name), works)
	f := &Evaluator{keptRuns: keptRuns{hook: out.Name()}, g: g, turn: dispatch.Showing, triggers: inputsOf(works)}
	f.due = func(ev occurrence.Observed) (dispatch.Job, bool) {
		return dispatch.Job{Why: occurrence.Of(f.hook, occurrence.OnEvent)}.CausedBy(causesOf(ev)...), true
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
			causes := g.disp.CausesOf(ctx)
			ran, changes := passing.Ran{Evaluator: out.Name(), At: to.At, Moved: moved, Was: healthOf(to.Was), Health: healthOf(to.Is)}, changesOf(causes)
			for _, c := range changes {
				c.Through(ran)
			}
			if moved {
				soFar := passing.SoFar(changes)
				if ran.TurnedRed() {
					out.Keeps(soFar)
				}
				is = toWhoListens{out.Wired().HeardBy, putOut(out.Name(), to, causes, soFar)}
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

func putOut[V any](name string, is evaluating.Moved[V], causes []dispatch.Cause, soFar []passing.Change) occurrence.Observed {
	return occurrence.Observed{ID: is.At.Format(time.RFC3339Nano), At: is.At, Stream: name, Data: map[string]any{theOutput: is, theCauses: causes, theirSoFar: soFar}}
}

func outputIn[V any](ev occurrence.Observed) (is evaluating.Moved[V], there bool) {
	is, there = ev.Data[theOutput].(evaluating.Moved[V])
	return is, there && !is.Gone
}

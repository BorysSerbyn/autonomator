package looper

import (
	"context"
	"errors"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/outside"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/state"
)

type ToRun struct {
	Of, Key any
	Polled  bool
}

type Running struct {
	stream string
	of     *Node
	should evaluating.Input[ToRun]
	opens  func(of any) func() (Source, error)
	goal   runningGoal
}

type runningGoal struct {
	state.NamedValue[runsBy]
	stream string
}

func (g *runningGoal) Called() string { return "whether " + g.stream + " should run" }

type runsBy struct {
	ToRun
	by *Runner
}

func (r runsBy) Same(as runsBy) bool { return r.Key == as.Key && r.by == as.by }

func (r *runsBy) isPolled() bool { return r != nil && r.by != nil && r.Polled }

func (r *runsBy) isLive() bool { return r.Of != nil && !r.Polled }

func Runs(of Thing, stream string, whether Goal, d Deed, should evaluating.Input[ToRun], opens func(of any) func() (Source, error)) *Running {
	n := of.node()
	r := &Running{stream: stream, of: n, should: should, opens: opens, goal: runningGoal{stream: stream}}
	n.runs = append(n.runs, r)
	n.Keeps(&r.goal, "")
	Decides(of, whether, evaluating.Of2(should, &n.loop.app.app().runner, func(is ToRun, by *runner) runsBy {
		if by == nil {
			return runsBy{ToRun: is}
		}
		return runsBy{is, by.Runner}
	}), &r.goal.NamedValue)
	Actuator(of, d, Pace{}, r.startsAndStops, ChangeToWhatIts(of, &r.goal))
	return r
}

func (r *Running) IsPolled() evaluating.Input[bool] {
	return evaluating.Of1(&r.goal.NamedValue, (*runsBy).isPolled)
}

func (r *Running) Polled() *ToRun {
	if should := r.goal.Load(); should.isPolled() {
		return &should.ToRun
	}
	return nil
}

func (n *Node) RunsItsStreams(by *Runner) {
	for _, r := range n.runs {
		if should := evaluating.Now(r.should); should.Of != nil {
			r.starts(by, should)
		}
	}
}

func (r *Running) starts(by *Runner, should ToRun) {
	by.Start(outside.Run{Stream: r.stream, Key: should.Key, Open: r.opens(should.Of)})
}

func (r *Running) startsAndStops() Job {
	should := r.goal.Load()
	if should == nil || should.by == nil || r.of.loop.runs(r.stream) != r {
		return Job{}
	}
	key, runs := should.by.Running(r.stream)
	switch {
	case should.isLive() && (!runs || key != should.Key):
		return Do(func(context.Context) error {
			r.starts(should.by, should.ToRun)
			return nil
		})
	case !should.isLive() && runs:
		return Do(func(context.Context) error { should.by.End(r.stream); return nil })
	}
	return Job{}
}

func (l *Loop) runs(stream string) *Running {
	for _, x := range l.All() {
		for _, r := range x.node().runs {
			if r.stream == stream {
				return r
			}
		}
	}
	return nil
}

func (a *App) stopsTheStreamsOfWhatsGone() Job {
	by := a.runner.Load()
	if by == nil {
		return Job{}
	}
	gone := slices.DeleteFunc(by.Names(), func(stream string) bool { return a.loop.runs(stream) != nil })
	if len(gone) == 0 {
		return Job{}
	}
	return Do(func(context.Context) error {
		for _, stream := range gone {
			by.End(stream)
		}
		return nil
	})
}

func (l *Loop) RunsStreams(w Write, by *Runner) { _ = l.app.app().runner.Holds(w, runner{by}) }

type Goal struct {
	What    string
	Decides Deed
}

var ErrGoalUnknown = errors.New("it couldn't be worked out, and the log says why")

func Decides[V any](of Thing, goal Goal, works evaluating.Function[V], is *state.NamedValue[V]) *Hook {
	out := Evaluator(of, goal.What, works)
	return Controller(of, goal.Decides, func(Turn) (Change[Thing], error) {
		should, _, known := out.Last()
		switch {
		case !known:
			return nil, ErrGoalUnknown
		case state.Same(is.Load(), &should):
			return nil, nil
		}
		return func(w Write, _ Thing) error { return is.Holds(w, should) }, nil
	}, OutputOf(out))
}

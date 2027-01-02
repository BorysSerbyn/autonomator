package looper

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/passing"
)

func Sensor[T Thing](of T, d Deed, read Reading[T], on ...FromOutside) *Hook {
	return read.as(sequencer.Sensor, of, d, on)
}

func Asked[T Thing](of T, d Deed, hear Reading[T], on ...FromOutside) *Hook {
	return hear.as(sequencer.Asked, of, d, on)
}

func Controller[T Thing](of T, d Deed, decide Deciding[T], on FromInside) *Hook {
	return decide.as(sequencer.Controller, of, d, on)
}

func Builder[T Thing](of T, d Deed, decide Deciding[T], on FromInside) *Hook {
	return decide.as(sequencer.Builder, of, d, on)
}

func Unawaited[T Thing](of T, d Deed, decide Deciding[T], on FromInside) *Hook {
	return decide.as(sequencer.Unawaited, of, d, on)
}

func Actuator(of Thing, d Deed, p Pace, act func() Job, on FromState) *Hook {
	return of.node().hook(sequencer.Actuator, d.Paced(p), evaluating.Fixed([]trigger{on.trigger}), func(context.Context, Fired) (puts, error) {
		return dispatches(of, act()), nil
	})
}

func Automator(of Thing, d Deed, start func(by Fired) Job, on evaluating.Input[[]FromOutside]) *Hook {
	return of.node().hook(sequencer.Automator, d.Within(0), evaluating.Of1(on, heardOutside), func(_ context.Context, by Fired) (puts, error) {
		return dispatches(of, start(by)), nil
	})
}

func Evaluator[V any](of Thing, called string, works evaluating.Function[V]) *evaluating.Output[V] {
	n := of.node()
	output := evaluating.NewOutput(PartOf(of.Key(), called), works)
	n.evaluators = append(n.evaluators, evaluator(n, output, works))
	return output
}

func Reporter[V any](of Thing, d Deed, tell Telling[V], on FromEvaluator[V]) *Hook {
	return of.node().hook(sequencer.Reporter, d, evaluating.Fixed([]trigger{on.trigger}), func(_ context.Context, by Fired) (puts, error) {
		var each []func()
		for _, ev := range by.Events {
			if is, there := outputIn[V](ev); there {
				if does := tell(is, ev.Says.(*news).soFar); does != nil {
					each = append(each, does)
				}
			}
		}
		if each == nil {
			return puts{}, nil
		}
		return dispatches(of, Do(func(context.Context) error {
			for _, does := range each {
				does()
			}
			return nil
		})), nil
	})
}

type (
	Change[T Thing]   func(w Write, of T) error
	Reading[T Thing]  func(ctx context.Context, by Fired) (Change[T], error)
	Deciding[T Thing] func(on Turn) (Change[T], error)
	Telling[V any]    func(is evaluating.Moved[V], soFar []passing.Change) (does func())
)

func (read Reading[T]) as(kind sequencer.Kind, of T, d Deed, on []FromOutside) *Hook {
	return of.node().hook(kind, d, evaluating.Fixed(heardOutside(on)), func(ctx context.Context, by Fired) (puts, error) {
		change, err := read(ctx, by)
		return writes(of, change), err
	})
}

func (decide Deciding[T]) as(kind sequencer.Kind, of T, d Deed, on FromInside) *Hook {
	return of.node().hook(kind, d, evaluating.Fixed([]trigger{on.inside()}), func(_ context.Context, by Fired) (puts, error) {
		change, err := decide(by.Turn)
		return writes(of, change), err
	})
}

func heardOutside(each []FromOutside) []trigger {
	to := make([]trigger, len(each))
	for i, t := range each {
		to[i] = t.trigger
	}
	return to
}

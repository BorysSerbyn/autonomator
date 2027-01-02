package sequencer

import (
	"context"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/passing"
)

func (r *recorder) another() *recorder {
	return &recorder{t: r.t, Sequencer: &Sequencer{Going: r.Going, Changes: stateChanges, Time: itsTime, Stands: anyHook, StuckOrNot: func(string) {}, Between: func(do func()) { do() }}}
}

func TestAHookWaitsForWhatItAsksOfAnotherLoop(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, one *recorder) {
		other := one.another()
		other.hook("slow", Controller, 10*time.Second, "b")
		var waited time.Duration
		one.hears(&hook{name: "asks", kind: Actuator, runs: func(ctx context.Context, _ Fired) error {
			began := time.Now()
			_ = other.Follows(ctx, Event{Stream: "b"})(ctx)
			waited = time.Since(began)
			return nil
		}}, "a")
		one.Takes(t.Context(), Event{Stream: "a"})
		one.Going.Wait()
		if waited != 10*time.Second {
			t.Errorf("it waited %s for a hook that takes 10s", waited)
		}
	})
}

func TestAnEvaluatorTellsAnotherLoop(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, one *recorder) {
		other := one.another()
		var because []*passing.Change
		other.hears(&hook{name: "hears it", kind: Actuator, runs: func(_ context.Context, by Fired) error {
			because = by.Because
			return nil
		}}, stateChanges)
		one.hears(&hook{name: "works it out", kind: Evaluator, runs: func(ctx context.Context, _ Fired) error {
			other.Takes(ctx, Event{Stream: stateChanges})
			return nil
		}}, stateChanges)
		one.Takes(t.Context(), Event{Stream: stateChanges})
		one.Going.Wait()
		if len(because) != 1 || !because[0].Because.IsZero() {
			t.Errorf("the other loop's hook ran because of %v, not of a change of its own", because)
		}
	})
}

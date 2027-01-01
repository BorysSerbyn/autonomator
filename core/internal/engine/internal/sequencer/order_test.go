package sequencer

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestEachKindWaitsForWhatItReliesOnAndNobodyForTheRest(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		kinds := map[string]Kind{"builder": Builder, "sensor": Sensor, "automator": Automator, "unawaited": Unawaited, "controller": Controller, "evaluator": Evaluator, "actuator": Actuator, "reporter": Reporter}
		began := time.Now()
		for name, kind := range kinds {
			r.hook(name, kind, 0, stateChanges).runs = func(context.Context, Fired) error {
				r.did(fmt.Sprintf("%s %s", time.Since(began), name))
				takes := 100 * time.Millisecond
				if kind == Sensor || kind == Automator || kind == Unawaited {
					takes = time.Hour
				}
				time.Sleep(takes)
				return nil
			}
		}
		r.says("a")
		r.Going.Wait()
		got := r.got()
		slices.Sort(got)
		if want := []string{"0s builder", "100ms automator", "100ms controller", "100ms sensor", "100ms unawaited", "200ms evaluator", "300ms actuator", "300ms reporter"}; !slices.Equal(got, want) {
			t.Errorf("they began at %q", got)
		}
	})
}

func TestALaterKindWaitsUntilNothingOfAnEarlierOneIsLeft(t *testing.T) {
	onAFakeClock(t, func(_ *testing.T, r *recorder) {
		settles := r.hook("settles", Controller, 0, stateChanges)
		settles.runs = func(ctx context.Context, by Fired) error {
			time.Sleep(100 * time.Millisecond)
			r.did("settles " + label(by.Observed))
			if by.Observed[0].Type == "first" {
				r.Takes(ctx, changed("what that changed"))
			}
			return nil
		}
		r.hook("shows", Evaluator, 0, stateChanges)
		r.hook("acts", Actuator, 0, stateChanges)
		r.says("first")
		r.Going.Wait()
		r.wants("ran", "settles first", "settles what that changed", "shows first+what that changed", "acts first", "acts what that changed")
	})
}

func TestWhatWaitedBehindItsOwnRunWaitsForAnEarlierKindToo(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		r.hook("settles", Controller, 200*time.Millisecond, "another stream")
		r.hook("acts", Actuator, 100*time.Millisecond, stateChanges)
		r.says("first", "second")
		r.Takes(t.Context(), Event{Stream: "another stream", Type: "now"})
		r.says("third")
		r.Going.Wait()
		r.wants("ran", "acts first", "settles now", "acts second", "acts third")
	})
}

func TestOnlyAStuckHookOrTheLimitLetsALaterKindPass(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		r.hook("hangs", Controller, time.Hour, stateChanges).atMost = 300 * time.Millisecond
		r.hook("takes long", Controller, time.Hour, "long")
		r.hook("acts", Actuator, 0, stateChanges, "long")
		r.says("a")
		time.Sleep(299 * time.Millisecond)
		r.wants("before it's stuck")
		time.Sleep(2 * time.Millisecond)
		r.wants("once it's stuck", "acts a")

		r.Takes(t.Context(), Event{Stream: "long", Type: "b"})
		time.Sleep(WaitsAtMost - time.Millisecond)
		r.wants("within the limit")
		time.Sleep(2 * time.Millisecond)
		r.wants("past it", "acts b")
		r.Takes(t.Context(), Event{Stream: "long", Type: "c"})
		synctest.Wait()
		r.wants("the one that takes long is waited for once", "acts c")
		r.Going.Wait()
	})
}

func TestNothingElseGoesWhileTheGraphIsBuiltUnlessWhatBuildsItIsStuck(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		builds := r.hook("builds", Builder, 0, stateChanges)
		builds.atMost = 10 * time.Minute
		takes := 5 * time.Minute
		builds.runs = func(context.Context, Fired) error { time.Sleep(takes); return nil }
		for kind := Sensor; kind < kinds; kind++ {
			r.hook("another"+strconv.Itoa(int(kind)), kind, 0, stateChanges)
		}
		r.says("a")
		time.Sleep(5*time.Minute - time.Millisecond)
		r.wants("while it's built")
		r.Going.Wait()
		if got := r.got(); len(got) != int(kinds-Sensor) {
			t.Errorf("once it's built: %q", got)
		}
		takes = time.Hour
		r.says("b")
		time.Sleep(10*time.Minute + time.Millisecond)
		if got := r.got(); len(got) != int(kinds-Sensor) {
			t.Errorf("once it's stuck: %q", got)
		}
		r.Going.Wait()
	})
}

func (r *recorder) evaluator(name string, works func() int, from ...string) *hook {
	was := 0
	h := &hook{name: name, kind: Evaluator, wants: func(ev Event, _ bool) bool { return ev.Type != "a change is over" }}
	h.runs = func(ctx context.Context, _ Fired) error {
		r.did(name)
		if is := works(); is != was {
			was = is
			r.Takes(ctx, Event{Stream: name, At: time.Now(), Says: is})
		}
		return nil
	}
	r.hears(h, from...)
	return h
}

func TestAnEvaluatorNeverReadsSomeOfItsInputsNewAndOthersOld(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		state, one, three, between := 0, 0, 0, false
		r.Between = func(do func()) { between = true; do(); between = false }
		r.evaluator("top", func() int {
			if one != three || !between {
				t.Errorf("it's worked out from %d and %d, and between two changes: %v", one, three, between)
			}
			return one + three
		}, "one", "three")
		r.evaluator("three", func() int { three = one; return three }, "two", "one")
		r.evaluator("two", func() int { return one }, "one")
		r.evaluator("one", func() int { one = state; return one }, stateChanges)
		for state = range 4 {
			r.says(strconv.Itoa(state))
			r.Going.Wait()
		}
		r.wants("worked out", "one", "one", "two", "three", "top", "one", "two", "three", "top", "one", "two", "three", "top")
	})
}

func TestNoEvaluatorGoesBeforeOneOfALowerStepHoweverLongItWaited(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		r.hook("settles", Controller, time.Hour, stateChanges)
		n := 0
		next := func() int { n++; return n }
		r.evaluator("first", next, "late")
		r.evaluator("second", func() int {
			if n == 0 {
				r.Takes(t.Context(), Event{Stream: "late"})
			}
			return next()
		}, "first", "early")
		r.evaluator("third", next, "second", "early")
		r.says("a")
		r.Takes(t.Context(), Event{Stream: "early"})
		time.Sleep(WaitsAtMost + time.Millisecond)
		r.wants("they went", "second", "first", "second", "third")
	})
}

func TestAnEvaluatorThatWaitsGoesByItsNewStepOnceItsMoved(t *testing.T) {
	onAFakeClock(t, func(_ *testing.T, r *recorder) {
		n := 0
		next := func() int { n++; return n }
		r.evaluator("first", next, stateChanges)
		moves := r.evaluator("moves", next, stateChanges, "first")
		r.evaluator("second", next, stateChanges, "first")
		r.evaluator("third", next, stateChanges, "second")
		r.Between = func(do func()) {
			if do(); n == 1 {
				r.hears(moves, stateChanges, "third")
			}
		}
		r.says("a")
		r.Going.Wait()
		r.wants("they went", "first", "second", "third", "moves")
	})
}

func TestAControllerThatHearsAnEvaluatorIsDoneBeforeTheNextOneGoes(t *testing.T) {
	onAFakeClock(t, func(_ *testing.T, r *recorder) {
		n := 0
		next := func() int { n++; return n }
		r.evaluator("first", next, stateChanges)
		r.evaluator("last", next, "first")
		r.hook("settles", Controller, time.Millisecond, "first")
		r.says("a")
		r.Going.Wait()
		r.wants("they went", "first", "settles ", "last")
	})
}

func TestACircleOfEvaluatorsAndAStreamOfAStreamAreRefusedAndChangeNothing(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		one := r.evaluator("one", func() int { return 1 }, stateChanges)
		two := &hook{name: "two", kind: Evaluator}
		if _, err := r.Subscribe(map[Hook][]Topic{one: {{From: "two"}}, two: {{From: "one"}}}); err == nil {
			t.Error("a circle is taken")
		}
		if _, err := r.Subscribe(map[Hook][]Topic{&hook{name: "mail", kind: Stream}: {{From: "calls"}}}); err == nil {
			t.Error("a stream listens to a stream")
		}
		if is := r.Subscribers(anyHook); !slices.Equal(is, []Hook{one}) || !r.HearsAlready(one, []Topic{{From: stateChanges}}) || r.Step(one) != 1 {
			t.Errorf("it's now %v", is)
		}
	})
}

func (r *recorder) runsWild(name string) (stops func()) {
	var over atomic.Bool
	r.hook(name, Controller, 0, name).runs = func(ctx context.Context, _ Fired) error {
		if !over.Load() {
			r.Takes(ctx, Event{Stream: name})
		}
		time.Sleep(time.Millisecond)
		return nil
	}
	r.Takes(r.t.Context(), Event{Stream: name})
	return func() { over.Store(true) }
}

func TestChangesThatNeverEndHoldTheLaterKindsBackForNoLongerThanTheLimit(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		defer r.runsWild("a controller")()
		r.hook("shows", Evaluator, 0, stateChanges)
		r.hook("acts", Actuator, 0, stateChanges)
		const lasts = 6 * WaitsAtMost
		for n := range int(lasts / time.Millisecond) {
			r.says(strconv.Itoa(n))
			time.Sleep(time.Millisecond)
		}
		times := map[string]int{}
		for _, ran := range r.got() {
			times[ran[:4]]++
		}
		if times["show"] < 5 || times["acts"] < 5 {
			t.Errorf("within %s: %v", lasts, times)
		}
	})
}

func TestOnceTheLimitIsPastWhatBuildsTheGraphStillGoesFirst(t *testing.T) {
	onAFakeClock(t, func(_ *testing.T, r *recorder) {
		defer r.runsWild("a controller")()
		r.hook("builds", Builder, time.Minute, "what exists")
		r.evaluator("first", nil, stateChanges).runs = func(ctx context.Context, _ Fired) error {
			time.Sleep(time.Millisecond / 3)
			r.did("first")
			r.Takes(ctx, Event{Stream: "what exists", Type: "now"}, Event{Stream: "first"})
			return nil
		}
		r.evaluator("second", func() int { return 1 }, "first")
		r.says("a")
		time.Sleep(WaitsAtMost + time.Minute - time.Millisecond)
		r.wants("while it's built", "first")
		time.Sleep(2 * WaitsAtMost)
		r.wants("once it's built", "builds now", "second")
	})
}

func TestWhatAChangeSetsOffWaitsOnceForNoLongerThanTheLimitHoweverManyStepsItHas(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		defer r.runsWild("a controller")()
		n, from := 0, stateChanges
		var shown atomic.Int64
		for step := range 6 {
			name := "step " + strconv.Itoa(step)
			r.evaluator(name, func() int { time.Sleep(2 * time.Millisecond); n++; shown.Store(time.Now().UnixNano()); return n }, from)
			from = name
		}
		for range 3 {
			began := time.Now()
			r.says("a")
			time.Sleep(3 * WaitsAtMost)
			if waited := time.Unix(0, shown.Load()).Sub(began); waited < WaitsAtMost || waited > WaitsAtMost+20*time.Millisecond {
				t.Errorf("it was shown after %s, with a limit of %s", waited, WaitsAtMost)
			}
		}
	})
}

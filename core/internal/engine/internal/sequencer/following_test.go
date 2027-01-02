package sequencer

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestWhoeverFollowsAnEventWaitsForAllItSetOffAndIsToldHowHearingItWent(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		var left atomic.Int64
		left.Store(5)
		failed := errors.New("it didn't go well")
		r.hook("chain", Controller, 0, stateChanges).runs = func(ctx context.Context, _ Fired) error {
			time.Sleep(time.Second)
			is := left.Add(-1)
			if is > 0 {
				r.Takes(ctx, changed(strconv.Itoa(int(is))))
			}
			if is == 4 {
				return failed
			}
			return errors.New("nor did what it set off")
		}
		r.evaluator("shows", func() int { return 5 - int(left.Load()) }, stateChanges)
		r.hook("acts", Actuator, time.Second, "shows")
		if err := r.Follows(t.Context(), changed("first"))(t.Context()); err == nil || err.Error() != failed.Error() || left.Load() != 0 {
			t.Errorf("%d are left: %v", left.Load(), err)
		}
		if got := r.got(); !slices.Contains(got, "acts ") {
			t.Errorf("it waited for %q", got)
		}
	})
}

func TestWhatABusyHookSetsOffIsFollowedByWhoeverComesMeanwhile(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		r.hook("follows", Controller, 3*time.Second, "another stream")
		settles := r.hook("settles", Controller, 0, stateChanges)
		settles.runs = func(ctx context.Context, by Fired) error {
			time.Sleep(time.Second)
			if label(by.Observed) == "first" {
				r.Takes(ctx, Event{Stream: "another stream", Type: "set off"})
			}
			return nil
		}
		r.says("first")
		if err := r.Follows(t.Context(), changed("second"))(t.Context()); err != nil {
			t.Error(err)
		}
		r.wants("done by then", "follows set off")
	})
}

func TestARunThatTellsOfAChangeDoesntWaitForWhoHearsIt(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		r.hook("hears", Sensor, time.Second, "another stream")
		r.hook("says", Controller, 0, stateChanges).runs = func(ctx context.Context, _ Fired) error {
			began := time.Now()
			err := r.Follows(ctx, Event{Stream: "another stream", Type: "its own"})(ctx)
			if r.did("went on"); err != nil || time.Since(began) > 0 {
				t.Errorf("it waited %s: %v", time.Since(began), err)
			}
			return nil
		}
		if err := r.Follows(t.Context(), changed("a"))(t.Context()); err != nil {
			t.Error(err)
		}
		r.wants("and whoever follows it does", "went on", "hears its own")
	})
}

func TestWhoeverWaitsForThoseThatHeardItIsToldHowTheyWentAndNotWhatFollowed(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		failed := errors.New("it failed")
		r.hook("follows", Controller, time.Hour, "another stream")
		r.hook("fails", Automator, 0, stateChanges).runs = func(ctx context.Context, _ Fired) error {
			time.Sleep(time.Second)
			r.Takes(ctx, Event{Stream: "another stream"})
			return failed
		}
		began := time.Now()
		if err := r.Heard(t.Context(), false, changed("a"))(t.Context()); !errors.Is(err, failed) || time.Since(began) != time.Second {
			t.Errorf("after %s: %v", time.Since(began), err)
		}
		r.Going.Wait()
	})
}

func TestAHookIsDoneOnceItHeardWhatCameBeforeTheQuestion(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		r.hook("settles", Controller, 500*time.Millisecond, stateChanges)
		acts := r.hook("acts", Actuator, 0, stateChanges)
		acts.runs = func(_ context.Context, by Fired) error {
			r.did("acts " + label(by.Observed))
			if by.Observed[0].Type == "a" {
				r.says("something newer")
			}
			return nil
		}
		r.says("a")
		if err := r.OnceDone(t.Context(), acts); err != nil {
			t.Error(err)
		}
		r.wants("done by then", "settles a", "acts a")
		if err := r.OnceDone(t.Context(), &hook{name: "has nothing to do", kind: Sensor}); err != nil {
			t.Error(err)
		}
	})
}

func TestAHookIsStuckPastItsOwnTimeAndWhoeverWaitsForItIsTold(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		r.StuckOrNot = func(hook string) { r.did(fmt.Sprintf("%s is stuck: %v", hook, r.StuckPast(hook) > 0)) }
		h := r.hook("h", Sensor, 0, stateChanges)
		h.atMost = 3 * time.Minute
		h.runs = func(_ context.Context, by Fired) error {
			if label(by.Observed) == "hangs" {
				time.Sleep(4 * time.Minute)
			}
			r.did("h " + label(by.Observed))
			return nil
		}
		began := time.Now()
		runs := r.Heard(t.Context(), false, changed("hangs"))
		time.Sleep(time.Minute)
		behind := r.Follows(t.Context(), changed("waits behind it"))
		errRuns, errBehind := runs(t.Context()), behind(t.Context())
		if !errors.Is(errRuns, ErrStuck) || !errors.Is(errBehind, ErrStuck) || time.Since(began) != 3*time.Minute {
			t.Errorf("whoever waited was told after %s: %v, and %v", time.Since(began), errRuns, errBehind)
		}
		if err := r.Heard(t.Context(), false, changed("comes later"))(t.Context()); !errors.Is(err, ErrStuck) || time.Since(began) != 3*time.Minute {
			t.Errorf("whoever comes later waits until %s: %v", time.Since(began), err)
		}
		r.Going.Wait()
		got := r.got()
		if late := slices.Index(got, "h waits behind it+comes later"); late < 0 || !slices.Equal(slices.Delete(slices.Clone(got), late, late+1), []string{"h is stuck: true", "h hangs", "h is stuck: false"}) {
			t.Errorf("in the end: %q", got)
		}
	})
}

func TestWhoFollowsIsPassedOnOnceHoweverEventsMerge(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		const rounds = 45
		runs, most := 0, 0
		for _, name := range []string{"one", "another"} {
			r.hook(name, Controller, 0, stateChanges).runs = func(ctx context.Context, _ Fired) error {
				r.of.Lock()
				defer r.of.Unlock()
				r.mu.Lock()
				most = max(most, len(runIn(ctx).awaited))
				r.mu.Unlock()
				if runs++; runs < rounds {
					r.Follows(ctx, changed("one"), changed("another"))
				}
				return nil
			}
		}
		if err := r.Follows(t.Context(), changed("first"))(t.Context()); err != nil || runs < rounds || most > 2*runs {
			t.Errorf("%v: %d runs, with up to %d awaiting one", err, runs, most)
		}
	})
}

func TestAChangeIsOverOnceNoEvaluatorItSetOffIsLeft(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		n := 0
		next := func() int { n++; return n }
		r.evaluator("first", next, stateChanges)
		r.hook("settles", Controller, time.Second/2, "first")
		r.evaluator("last", next, "first", "another stream")
		r.hook("remembers", Unawaited, 0, stateChanges).wants = func(Event, bool) bool { return r.AnyOver() }
		r.says("a")
		time.Sleep(time.Millisecond)
		r.says("b")
		if synctest.Wait(); r.AnyOver() {
			t.Error("one is over while what it set off isn't done")
		}
		r.Going.Wait()
		if over := r.TakesOutWhatsOver(); len(over) != 2 || r.AnyOver() {
			t.Errorf("over: %v", over)
		}
		if got := r.got(); !slices.Contains(got, "remembers a change is over") {
			t.Errorf("ran %q", got)
		}
	})
}

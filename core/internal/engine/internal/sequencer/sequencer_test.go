package sequencer

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

func TestTheSameEventNeverWaitsTwiceAndNoOtherIsLeftOut(t *testing.T) {
	onAFakeClock(t, func(_ *testing.T, r *recorder) {
		r.hook("quick", Automator, 0, stateChanges)
		r.hook("slow", Automator, time.Second, stateChanges)
		for range 3 {
			r.says("a", "b")
			time.Sleep(time.Millisecond)
		}
		synctest.Wait()
		r.wants("the quick one", "quick a", "quick b", "quick a", "quick b", "quick a", "quick b")
		r.Going.Wait()
		r.wants("the slow one", "slow a", "slow b", "slow a")
	})
}

func TestRedGreenRedIsHeardAsThree(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		tells := r.hook("tells", Reporter, 0, "health")
		tells.runs = func(_ context.Context, by Fired) error {
			time.Sleep(time.Second)
			for _, ev := range by.Observed {
				r.did(ev.Says.(string))
			}
			return nil
		}
		for _, is := range []string{"green", "red", "green", "red"} {
			r.Takes(t.Context(), Event{Stream: "health", At: time.Now(), Says: is})
			time.Sleep(time.Millisecond)
		}
		r.Going.Wait()
		r.wants("said", "green", "red", "green", "red")
	})
}

func TestAHookRunsOnceAtATimeAndHearsWhatComesMeanwhileAfter(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		at := 0
		h := r.hook("h", Controller, 0, stateChanges)
		h.runs = func(_ context.Context, by Fired) error {
			if at++; at > 1 {
				t.Error("it runs twice at a time")
			}
			time.Sleep(time.Second)
			at--
			r.did(label(by.Observed))
			return nil
		}
		r.says("first")
		time.Sleep(time.Millisecond)
		r.says("meanwhile")
		r.Going.Wait()
		r.wants("ran on", "first", "meanwhile")
	})
}

func TestAHookGoesOnlyForAnEventItWants(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		r.hook("h", Actuator, 0, stateChanges).wants = func(ev Event, again bool) bool { return ev.Type == "wanted" && !again }
		r.says("another", "wanted")
		r.Takes(t.Context(), Event{Stream: "a stream it doesn't hear", Type: "wanted"})
		r.Going.Wait()
		r.wants("ran on", "h wanted")
		if err := r.Heard(t.Context(), true, changed("wanted"))(t.Context()); err != nil {
			t.Fatal(err)
		}
		r.wants("handed on a second time")
	})
}

func TestAHookThatAsksForTheSameTwiceHearsItOnceAndIsntSubscribedAnew(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		h := r.hook("h", Sensor, 0, stateChanges, "another stream", stateChanges)
		asks := []Topic{{From: stateChanges}, {From: "another stream"}, {From: stateChanges}}
		for range 2 {
			if !r.HearsAlready(h, asks) {
				t.Errorf("it's subscribed anew to %v", asks)
			}
		}
		r.says("a")
		r.Going.Wait()
		r.wants("said once", "h a")
	})
}

func TestWhatsSaidWhileTheGraphIsBuiltReachesTheHooksThatMakes(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		builds := r.hook("builds", Builder, 0, "what exists")
		builds.runs = func(context.Context, Fired) error {
			time.Sleep(time.Minute)
			made := r.hook("made", Actuator, 0, "another stream")
			made.wants = func(Event, bool) bool { return true }
			r.did("built")
			return nil
		}
		r.Takes(t.Context(), Event{Stream: "what exists"})
		time.Sleep(time.Second)
		r.Takes(t.Context(), Event{Stream: "another stream", Type: "meanwhile"})
		r.Going.Wait()
		r.wants("ran", "built", "made meanwhile")
	})
}

func TestAHookFirstHearsWhatItListensToNowOnceEach(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		var heard []Topic
		h := &hook{name: "h", kind: Actuator, runs: func(_ context.Context, by Fired) error {
			for _, ev := range by.Observed {
				heard = append(heard, Topic{ev.Stream, ev.About})
			}
			return nil
		}}
		both := []Topic{{stateChanges, "mail: folder"}, {stateChanges, "mail: paused"}}
		for i, to := range [][]Topic{both[:1], both} {
			if _, err := r.Subscribe(map[Hook][]Topic{h: to}); err != nil {
				t.Fatal(err)
			}
			r.Takes(t.Context(), Event{Stream: "another stream"})
			r.Going.Wait()
			if !slices.Equal(heard, both[:i+1]) {
				t.Errorf("it heard %v, want %v", heard, both[:i+1])
			}
		}
	})
}

func TestAHookThatWentWhileItWaitedNeverRuns(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		var gone atomic.Bool
		r.Stands = func(h Hook) bool { return h.Name() != "goes" || !gone.Load() }
		r.hook("settles", Controller, time.Millisecond, stateChanges)
		r.hook("goes", Actuator, 0, stateChanges)
		ended := r.Heard(t.Context(), false, changed("a"))
		gone.Store(true)
		if err := ended(t.Context()); !errors.Is(err, errGone) {
			t.Errorf("whoever waited for it got %v", err)
		}
		r.wants("ran", "settles a")
	})
}

func TestAHookThatAsksToBeTriedAgainIsUnlessSomethingFiresItFirst(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		ctx, stops := context.WithCancel(t.Context())
		r.RunsUnder(ctx)
		h := r.hook("h", Actuator, 0, stateChanges)
		h.runs = func(_ context.Context, by Fired) error {
			r.did(label(by.Observed))
			by.Again(time.Minute)
			return nil
		}
		r.says("failed")
		time.Sleep(90 * time.Second)
		r.wants("tried again on the same", "failed", "failed")
		r.says("changed")
		time.Sleep(59 * time.Second)
		r.wants("before its next try", "changed")
		time.Sleep(2 * time.Second)
		r.wants("its next try", "changed")
		stops()
		r.Going.Wait()
		r.wants("once it stopped")
	})
}

func TestClosingLosesNothingThatCameBeforeTheLastHookWasDone(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		last := r.hook("last", Controller, time.Second, "first")
		r.hook("acts", Actuator, 0, stateChanges)
		done := last.runs
		last.runs = func(ctx context.Context, by Fired) error {
			r.Takes(ctx, changed("from the last"))
			return done(ctx, by)
		}
		r.Takes(t.Context(), Event{Stream: "first", Type: "begun"})
		closed := make(chan struct{})
		go func() { r.Close(); close(closed) }()
		time.Sleep(time.Millisecond)
		r.says("while it closes")
		<-closed
		r.wants("ran", "acts from the last", "acts while it closes", "last begun")
		if err := r.Heard(t.Context(), false, changed("after"))(t.Context()); !errors.Is(err, ErrDropped) {
			t.Errorf("once it had closed: %v", err)
		}
		r.wants("once it had closed")
	})
}

func TestNothingIsKeptOfAHookThatsDone(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		var gone atomic.Bool
		r.Stands = func(Hook) bool { return !gone.Load() }
		again := r.hook("gone before its next try", Actuator, 0, stateChanges)
		again.runs = func(_ context.Context, by Fired) error { by.Again(time.Second); return nil }
		r.says("a")
		synctest.Wait()
		gone.Store(true)
		r.Going.Wait()
		if r.hears(again); len(r.hooks) > 0 {
			t.Errorf("still kept: %v", r.hooks)
		}
		if _, err := r.Subscribe(map[Hook][]Topic{again: nil}); err != nil || len(r.Subscribers(anyHook)) > 0 || len(r.heardBy) > 0 {
			t.Errorf("still subscribed: %v, %v", r.heardBy, err)
		}
	})
}

func TestATickThatStillWaitsForASensorGivesWayToTheNext(t *testing.T) {
	onAFakeClock(t, func(t *testing.T, r *recorder) {
		heard := map[string][]time.Time{}
		for name, kind := range map[string]Kind{"sensor": Sensor, "automator": Automator} {
			r.hook(name, kind, 0, "the clock").runs = func(_ context.Context, by Fired) error {
				for _, ev := range by.Observed {
					tick, _ := occurrence.TickOf(ev)
					r.of.Lock()
					heard[name] = append(heard[name], tick.At)
					r.of.Unlock()
				}
				time.Sleep(time.Hour)
				return nil
			}
		}
		began := time.Now()
		ticks := func(since, at time.Time) {
			r.Takes(t.Context(), Event{Stream: "the clock", Type: occurrence.Ticked, At: at, Data: occurrence.Tick{Since: since, At: at}.Data()})
		}
		ticks(began, began)
		r.says("nothing the sensor hears")
		awake := began.Add(10 * time.Minute)
		ticks(began, awake)
		for i := range 20 {
			ticks(awake.Add(time.Duration(i)*time.Second), awake.Add(time.Duration(i+1)*time.Second))
		}
		r.Going.Wait()
		if want := []time.Time{began, awake, awake.Add(20 * time.Second)}; !slices.EqualFunc(heard["sensor"], want, time.Time.Equal) {
			t.Errorf("the sensor heard %v, want %v", heard["sensor"], want)
		}
		if len(heard["automator"]) != 22 {
			t.Errorf("the automator heard %d ticks", len(heard["automator"]))
		}
	})
}

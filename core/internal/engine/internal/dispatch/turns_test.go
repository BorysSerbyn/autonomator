package dispatch

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"
)

func inTurn(hook, id string, turn Turn) Due {
	d := due(hook, id, true)
	d.Batch, d.Turn = true, turn
	return d
}

func TestALaterTurnWaitsUntilNothingOfAnEarlierOneIsLeft(t *testing.T) {
	r := newRecorder()
	ctx := context.Background()
	run := r.d.Run
	r.d.Run = func(ctx context.Context, d Due) error {
		err := run(ctx, d)
		if label(d) == "settles" {
			r.d.SubmitAll(ctx, []Due{inTurn("another", "settles what that changed", Settling)})
		}
		return err
	}
	settles := r.gate("settles")
	r.d.SubmitAll(ctx, []Due{inTurn("acts", "acts", Acting), inTurn("shows", "shows", Showing), inTurn("one", "settles", Settling)})
	r.d.Submit(ctx, inTurn("sensor", "reads", Anytime))
	waitFor(t, func() bool { ran, _ := r.got(); return slices.Equal(ran, []string{"reads"}) })
	r.d.Submit(ctx, inTurn("acts", "again", Acting))
	close(settles)
	waitFor(t, func() bool { ran, _ := r.got(); return len(ran) == 5 })
	if ran, _ := r.got(); !slices.Equal(ran, []string{"reads", "settles", "settles what that changed", "shows", "acts+again"}) {
		t.Fatalf("ran %q", ran)
	}
}

func TestAHookThatHangsHoldsTheLaterTurnsBackOnceAndIsSaidToHang(t *testing.T) {
	r := newRecorder()
	r.d.WaitsAtMost, r.d.HangsAfter = 100*time.Millisecond, 150*time.Millisecond
	var mu sync.Mutex
	var said []bool
	r.d.Hangs = func(hook string, does bool) {
		mu.Lock()
		defer mu.Unlock()
		said = append(said, does)
	}
	hangs := func() []bool { mu.Lock(); defer mu.Unlock(); return slices.Clone(said) }
	ctx := context.Background()
	stuck := r.gate("stuck")
	r.d.SubmitAll(ctx, []Due{inTurn("one", "stuck", Settling), inTurn("shows", "first", Showing)})
	began := time.Now()
	waitFor(t, func() bool { ran, _ := r.got(); return slices.Equal(ran, []string{"first"}) })
	if waited := time.Since(began); waited < 80*time.Millisecond {
		t.Fatalf("it didn't wait: %s", waited)
	}
	began = time.Now()
	r.d.Submit(ctx, inTurn("shows", "second", Showing))
	waitFor(t, func() bool { ran, _ := r.got(); return slices.Equal(ran, []string{"first", "second"}) })
	if waited := time.Since(began); waited > 80*time.Millisecond {
		t.Fatalf("it waited for the one that hangs again: %s", waited)
	}
	waitFor(t, func() bool { return slices.Equal(hangs(), []bool{true}) })
	close(stuck)
	waitFor(t, func() bool { return slices.Equal(hangs(), []bool{true, false}) })
}

func TestASteadyStreamOfChangesHoldsTheLaterTurnsBackForNoLongerThanTheLimit(t *testing.T) {
	r := newRecorder()
	r.d.WaitsAtMost = 100 * time.Millisecond
	run := r.d.Run
	r.d.Run = func(ctx context.Context, d Due) error {
		if d.Turn == Settling {
			time.Sleep(3 * time.Millisecond)
		}
		return run(ctx, d)
	}
	ctx := context.Background()
	for began := time.Now(); time.Since(began) < 550*time.Millisecond; time.Sleep(time.Millisecond) {
		r.d.SubmitAll(ctx, []Due{inTurn("one", "settles", Settling), inTurn("shows", "shows", Showing)})
	}
	r.d.Wait()
	ran, _ := r.got()
	shown := len(slices.DeleteFunc(ran, func(id string) bool { return id[0:5] != "shows" }))
	if shown < 4 || shown > 40 {
		t.Fatalf("shown %d times in 550ms", shown)
	}
}

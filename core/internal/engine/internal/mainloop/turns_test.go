package mainloop

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/passing"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

func (r *recorder) evaluator(name string, step int, goesOnTo ...Hook) *hook {
	return &hook{name: name, step: step, way: Way{Turn: Showing}, runs: func(context.Context, Fired) error {
		r.GoesOnTo(goesOnTo)
		return r.runs(name)
	}}
}

func works(out ...Hook) Change { return Change{Evaluators: out, Is: &passing.Change{}} }

func TestALaterTurnWaitsUntilNothingOfAnEarlierOneIsLeft(t *testing.T) {
	r := newRecorder()
	r.also = func(id string) {
		if id == "settles" {
			r.Gives(t.Context(), r.given("another", "settles what that changed", Settling))
		}
	}
	settles := r.gate("settles")
	r.Gives(t.Context(), r.given("one", "settles", Settling), r.given("acts", "acts", Acting))
	r.Changed(t.Context(), works(r.evaluator("shows", 1)))
	r.Gives(t.Context(), r.given("sensor", "reads", Anytime))
	waitFor(t, func() bool { return slices.Equal(r.got(), []string{"reads"}) })
	r.Gives(t.Context(), r.given("acts", "again", Acting))
	close(settles)
	r.Going.Wait()
	if ran := r.got(); !slices.Equal(ran, []string{"reads", "settles", "settles what that changed", "shows", "acts+again"}) {
		t.Fatalf("ran %q", ran)
	}
}

func TestWhatWaitedBehindItsOwnRunWaitsForAnEarlierTurnToo(t *testing.T) {
	r := newRecorder()
	r.WaitsAtMost = time.Minute
	acts, settles := r.gate("first"), r.gate("settles")
	h := r.hook("acts", Acting)
	r.Gives(t.Context(), given(h, "first"))
	r.Gives(t.Context(), given(h, "second"))
	r.Gives(t.Context(), r.given("one", "settles", Settling))
	r.Gives(t.Context(), given(h, "third"))
	close(acts)
	waitFor(t, func() bool { return slices.Contains(r.got(), "first") })
	r.Gives(t.Context(), given(h, "fourth"))
	close(settles)
	r.Going.Wait()
	if ran := r.got(); !slices.Equal(ran, []string{"first", "settles", "second+third+fourth"}) {
		t.Fatalf("ran %q", ran)
	}
}

func TestAHookThatWentWhileItWaitedForItsTurnNeverRuns(t *testing.T) {
	r := newRecorder()
	var gone atomic.Bool
	r.Stands = func(h Hook) bool { return h.Name() != "goes" || !gone.Load() }
	settles := r.gate("settles")
	r.Gives(t.Context(), r.given("one", "settles", Settling))
	ended := r.Gives(t.Context(), r.given("goes", "goes", Acting))
	gone.Store(true)
	close(settles)
	if err := ended(t.Context()); !errors.Is(err, errGone) {
		t.Fatal(err)
	}
	if ran := r.got(); !slices.Equal(ran, []string{"settles"}) {
		t.Fatalf("ran %q", ran)
	}
}

func TestWhatJustCameStillWaitsWhenSomethingBesideItHasWaitedEnough(t *testing.T) {
	r := newRecorder()
	r.WaitsAtMost = time.Minute
	settles := r.gate("settles")
	r.Gives(t.Context(), r.given("one", "settles", Settling))
	long := &event{to: r.hook("long", Acting), wanted: true, until: time.Now().Add(-time.Second)}
	r.mu.Lock()
	r.arrives(long)
	r.mu.Unlock()
	r.Gives(t.Context(), r.given("fresh", "just came", Acting))
	waitFor(t, func() bool { return slices.Contains(r.got(), "long") })
	time.Sleep(20 * time.Millisecond)
	if ran := r.got(); !slices.Equal(ran, []string{"long"}) {
		t.Fatalf("ran %q while a controller hadn't finished", ran)
	}
	close(settles)
	r.Going.Wait()
	if ran := r.got(); !slices.Equal(ran, []string{"long", "settles", "just came"}) {
		t.Fatalf("ran %q", ran)
	}
}

func TestAHookNothingGoesOnWithIsForgottenHoweverItEnded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		finishes := make(chan struct{})
		var gone atomic.Bool
		l := newLoop()
		l.Stands = func(Hook) bool { return !gone.Load() }
		again := &hook{name: "gone before its next try", runs: func(_ context.Context, by Fired) error { by.Again(time.Second); return nil }}
		settles := &hook{name: "settles", way: Way{Turn: Settling}, runs: func(context.Context, Fired) error { <-finishes; return nil }}
		l.Gives(t.Context(), given(again, "again"), given(settles, "settles"))
		synctest.Wait()
		gone.Store(true)
		time.Sleep(2 * time.Second)
		close(finishes)
		l.Going.Wait()
		l.Close()
		l.Gives(t.Context(), given(settles, "came after the last"))
		if len(l.hooks) > 0 {
			t.Fatalf("still kept: %v", l.hooks)
		}
	})
}

func TestAHookThatHangsHoldsTheLaterTurnsBackOnce(t *testing.T) {
	r := newRecorder()
	r.WaitsAtMost = 100 * time.Millisecond
	stuck := r.gate("stuck")
	acts := r.hook("acts", Acting)
	began := time.Now()
	r.Gives(t.Context(), r.given("one", "stuck", Settling), given(acts, "first"))
	waitFor(t, func() bool { return slices.Equal(r.got(), []string{"first"}) })
	if waited := time.Since(began); waited < 80*time.Millisecond {
		t.Fatalf("it didn't wait: %s", waited)
	}
	began = time.Now()
	r.Gives(t.Context(), given(acts, "second"))
	waitFor(t, func() bool { return slices.Equal(r.got(), []string{"first", "second"}) })
	if waited := time.Since(began); waited > 80*time.Millisecond {
		t.Fatalf("it waited for the one that hangs again: %s", waited)
	}
	close(stuck)
	r.Going.Wait()
}

func TestASteadyStreamOfChangesHoldsTheLaterTurnsBackForNoLongerThanTheLimit(t *testing.T) {
	r := newRecorder()
	r.WaitsAtMost = 100 * time.Millisecond
	settles, acts := r.hook("settles", Settling), r.hook("acts", Acting)
	shows := r.evaluator("shows", 1)
	r.also = func(id string) {
		if id == "settles" {
			time.Sleep(3 * time.Millisecond)
		}
	}
	r.hearing["part"] = []Trigger{hearsAPart{hook: settles}, hearsAPart{hook: acts}}
	for began := time.Now(); time.Since(began) < 550*time.Millisecond; time.Sleep(time.Millisecond) {
		c := works(shows)
		c.Parts = []Part{{Name: "part"}}
		r.Changed(t.Context(), c)
	}
	r.Going.Wait()
	for _, later := range []string{"shows", "acts"} {
		times := len(slices.DeleteFunc(r.got(), func(id string) bool { return id != later }))
		if times < 4 || times > 40 {
			t.Errorf("%s %d times in 550ms", later, times)
		}
	}
}

func TestWhatAChangeSetsOffWaitsOnceForNoLongerThanTheLimitHoweverManyStepsItHas(t *testing.T) {
	const steps, limit = 6, 100 * time.Millisecond
	r := newRecorder()
	r.WaitsAtMost = limit
	var over atomic.Bool
	var settled atomic.Int64
	for _, name := range []string{"one", "another"} {
		h := &hook{name: name, way: Way{Turn: Settling}}
		h.runs = func(ctx context.Context, _ Fired) error {
			time.Sleep(time.Millisecond)
			settled.Add(1)
			if !over.Load() {
				r.Gives(ctx, given(h, "again"))
			}
			return nil
		}
		r.Gives(t.Context(), given(h, "first"))
	}
	t.Cleanup(func() { over.Store(true); r.Going.Wait() })
	shown := make(chan time.Time, 1)
	next := &hook{name: "step 6", step: steps, way: Way{Turn: Showing}, runs: func(context.Context, Fired) error { shown <- time.Now(); return nil }}
	for n := steps - 1; n > 0; n-- {
		next = r.evaluator("step "+strconv.Itoa(n), n, next)
	}
	for range 3 {
		for seen := settled.Load(); settled.Load() < seen+6; {
			time.Sleep(time.Millisecond)
		}
		began := time.Now()
		r.Changed(t.Context(), works(next))
		select {
		case at := <-shown:
			if waited := at.Sub(began); waited < limit*8/10 || waited > limit*2 {
				t.Fatalf("it took %s, with a limit of %s", waited, limit)
			}
		case <-time.After(20 * limit):
			t.Fatal("it was never shown")
		}
	}
}

func TestThePipesAreWorkedOutOnceEachInTheOrderOfTheirSteps(t *testing.T) {
	r := newRecorder()
	settles := r.gate("settles")
	r.Gives(t.Context(), r.given("one", "settles", Settling))
	last := r.evaluator("last", 3)
	middle := r.evaluator("middle", 2, last)
	r.Changed(t.Context(), works(last, r.evaluator("first", 1, middle, last)))
	r.Changed(t.Context(), works(middle))
	close(settles)
	r.Going.Wait()
	if ran := r.got(); !slices.Equal(ran, []string{"settles", "first", "middle", "last"}) {
		t.Fatalf("ran %q", ran)
	}
}

func TestAControllerThatHearsAPipeIsDoneBeforeTheNextPipeIsWorkedOut(t *testing.T) {
	r := newRecorder()
	settles := r.hook("settles", Settling)
	first := r.evaluator("first", 1, r.evaluator("last", 2))
	goesOn := first.runs
	first.runs = func(ctx context.Context, by Fired) error {
		r.PutsOut(occurrence.Observed{ID: "settles"}, []Hook{settles})
		return goesOn(ctx, by)
	}
	r.Changed(t.Context(), works(first))
	r.Going.Wait()
	if ran := r.got(); !slices.Equal(ran, []string{"first", "settles", "last"}) {
		t.Fatalf("ran %q", ran)
	}
}

func TestNothingActsWhileTheGraphIsBuiltUnlessWhatBuildsItHangs(t *testing.T) {
	r := newRecorder()
	r.WaitsAtMost = 10 * time.Millisecond
	r.also = func(id string) {
		if id == "builds" {
			r.Gives(t.Context(), r.given("another", "builds the rest", Building))
		}
	}
	others := []Given{r.given("sensor", "reads", Anytime), r.given("controller", "settles", Settling), r.given("actuator", "acts", Acting)}
	built, stuck := r.gate("builds"), r.gate("stuck")
	r.Gives(t.Context(), append([]Given{r.given("one", "builds", Building)}, others...)...)
	r.Changed(t.Context(), works(r.evaluator("shows", 1)))
	time.Sleep(50 * time.Millisecond)
	if ran := r.got(); len(ran) > 0 {
		t.Fatalf("ran %q as the graph was built", ran)
	}
	close(built)
	r.Going.Wait()
	if ran := r.got(); len(ran) != 6 || !slices.Equal(ran[:2], []string{"builds", "builds the rest"}) {
		t.Fatalf("ran %q", ran)
	}
	hangs := r.given("one", "stuck", Building)
	hangs.To.(*hook).way.AtMost = 200 * time.Millisecond
	r.Gives(t.Context(), append([]Given{hangs}, others...)...)
	waitFor(t, func() bool { return len(r.got()) == 9 })
	close(stuck)
	r.Going.Wait()
}

func TestWhoAwaitsWhatFollowsIsPassedOnOnceHoweverEventsMerge(t *testing.T) {
	r := newRecorder()
	var mu sync.Mutex
	const rounds = 45
	var runs, most int
	var both []Given
	for _, name := range []string{"one", "another"} {
		both = append(both, given(&hook{name: name, way: Way{Turn: Settling}, runs: func(ctx context.Context, _ Fired) error {
			r.mu.Lock()
			awaiting := len(runIn(ctx).awaited)
			r.mu.Unlock()
			mu.Lock()
			runs, most = runs+1, max(most, awaiting)
			round := runs
			mu.Unlock()
			if round < rounds {
				r.GivesAndFollows(ctx, both...)
			}
			return nil
		}}, name))
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := r.GivesAndFollows(ctx, both...)(ctx); err != nil || runs < rounds || most > 2*runs {
		t.Fatalf("%v: %d runs, with up to %d awaiting one", err, runs, most)
	}
}

func TestAChangeIsOverOnceNoPipeItSetOffIsLeft(t *testing.T) {
	r := newRecorder()
	r.hearing["a change is over"] = []Trigger{hearsAPart{hook: r.hook("remembers", Anytime), hears: r.AnyOver}}
	middle := r.gate("middle")
	first, second := works(r.evaluator("first", 1, r.evaluator("middle", 2, r.evaluator("last", 3)))), works(r.evaluator("last", 3))
	r.Changed(t.Context(), first)
	waitFor(t, r.has("middle"))
	r.Changed(t.Context(), second)
	if r.AnyOver() {
		t.Fatal("one is over while what it set off isn't done")
	}
	close(middle)
	r.Going.Wait()
	over := r.TakesOutWhatsOver()
	if len(over) != 2 || !slices.Contains(over, first.Is) || !slices.Contains(over, second.Is) || r.AnyOver() {
		t.Fatalf("over: %v", over)
	}
	if ran := r.got(); !slices.Contains(ran, "remembers") {
		t.Fatalf("ran %q", ran)
	}
}

func TestWhatABusyHookSetsOffIsAwaitedByWhoeverComesMeanwhile(t *testing.T) {
	r := newRecorder()
	runs, goesOn := make(chan struct{}), make(chan struct{})
	var first sync.Once
	var followed atomic.Bool
	follows := &hook{name: "follows", way: Way{Turn: Settling}, runs: func(context.Context, Fired) error {
		time.Sleep(30 * time.Millisecond)
		followed.Store(true)
		return nil
	}}
	settles := &hook{name: "settles", way: Way{Turn: Settling}, runs: func(ctx context.Context, _ Fired) error {
		first.Do(func() {
			close(runs)
			<-goesOn
			r.GivesAndFollows(ctx, given(follows, "follows"))
		})
		return nil
	}}
	r.Gives(t.Context(), given(settles, "first"))
	<-runs
	ended := r.GivesAndFollows(t.Context(), given(settles, "second"))
	close(goesOn)
	if err := ended(t.Context()); err != nil || !followed.Load() {
		t.Fatalf("%v, and what the first set off was done: %v", err, followed.Load())
	}
}

func TestAHookIsStuckPastItsOwnTimeAndWhatFollowsIsAwaitedForAMinute(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRecorder()
		var mu sync.Mutex
		var stuck []bool
		r.StuckOrNot = func(hook string) { mu.Lock(); defer mu.Unlock(); stuck = append(stuck, r.IsStuck(hook)) }
		began := time.Now()
		after := func(at time.Duration, what string, is ...bool) {
			t.Helper()
			time.Sleep(time.Until(began.Add(at)))
			synctest.Wait()
			mu.Lock()
			defer mu.Unlock()
			if !slices.Equal(stuck, is) {
				t.Fatalf("%s: said %v, not %v", what, stuck, is)
			}
		}
		ended := func(wait func(context.Context) error) func() (time.Duration, error) {
			var at time.Duration
			var err error
			go func() { err = wait(t.Context()); at = time.Since(began) }()
			return func() (time.Duration, error) { return at, err }
		}
		builds, hangs := r.gate("builds"), r.gate("hangs+hangs")
		r.Gives(t.Context(), r.given("one", "builds", Building))
		h := r.hook("hook", Anytime)
		h.way.AtMost = 3 * time.Minute
		command := ended(r.GivesAndFollows(t.Context(), given(h, "hangs")))
		asks := ended(r.Gives(t.Context(), given(h, "hangs")))
		time.Sleep(50 * time.Second)
		close(builds)
		synctest.Wait()
		behind := ended(r.Gives(t.Context(), given(h, "waits behind it")))
		after(3*time.Minute+49*time.Second, "within its time")
		if at, err := command(); at != time.Minute || err == nil {
			t.Fatalf("a command waited %s for what follows: %v", at, err)
		}
		after(3*time.Minute+51*time.Second, "past its time", true)
		for _, who := range []func() (time.Duration, error){asks, behind} {
			if at, err := who(); at != 3*time.Minute+50*time.Second || !errors.Is(err, ErrStuck) {
				t.Fatalf("whoever asked for the hook waited %s: %v", at, err)
			}
		}
		if err := r.Gives(t.Context(), given(h, "comes later"))(t.Context()); !errors.Is(err, ErrStuck) || time.Since(began) != 3*time.Minute+51*time.Second {
			t.Fatalf("whoever asks once it's stuck waits until %s: %v", time.Since(began), err)
		}
		close(hangs)
		r.Going.Wait()
		after(4*time.Minute, "once it finished", true, false)
		if ran := strings.Join(r.got(), ", "); ran != "builds, hangs+hangs, waits behind it+comes later" {
			t.Fatalf("ran %s", ran)
		}
	})
}

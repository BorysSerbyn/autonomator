package dispatch

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

func inTurn(hook, id string, turn Turn) Job { return job(hook, id, Way{Merges: true, Turn: turn}) }

func TestALaterTurnWaitsUntilNothingOfAnEarlierOneIsLeft(t *testing.T) {
	r := newRecorder()
	r.also = func(id string) {
		if id == "settles" {
			r.d.Take(inTurn("another", "settles what that changed", Settling))
		}
	}
	settles := r.gate("settles")
	r.d.Take(inTurn("acts", "acts", Acting), inTurn("shows", "shows", Showing), inTurn("one", "settles", Settling))
	r.d.Take(inTurn("sensor", "reads", Anytime))
	waitFor(t, func() bool { ran, _ := r.got(); return slices.Equal(ran, []string{"reads"}) })
	r.d.Take(inTurn("acts", "again", Acting))
	close(settles)
	waitFor(t, func() bool { ran, _ := r.got(); return len(ran) == 5 })
	if ran, _ := r.got(); !slices.Equal(ran, []string{"reads", "settles", "settles what that changed", "shows", "acts+again"}) {
		t.Fatalf("ran %q", ran)
	}
}

func TestWhatWaitedBehindItsOwnRunWaitsForAnEarlierTurnToo(t *testing.T) {
	r := newRecorder()
	r.d.WaitsAtMost = time.Minute
	shows, settles := r.gate("first"), r.gate("settles")
	r.d.Take(inTurn("shows", "first", Showing))
	r.d.Take(inTurn("shows", "second", Showing))
	r.d.Take(inTurn("one", "settles", Settling))
	r.d.Take(inTurn("shows", "third", Showing))
	close(shows)
	waitFor(t, func() bool { return !r.d.Busy("shows") })
	r.d.Take(inTurn("shows", "fourth", Showing))
	close(settles)
	r.d.Wait()
	if ran, _ := r.got(); !slices.Equal(ran, []string{"first", "settles", "second+third+fourth"}) {
		t.Fatalf("ran %q", ran)
	}
}

func TestAHookDroppedWhileItWaitsForItsTurnNeverRunsWhereverItsTurnMovedTo(t *testing.T) {
	r := newRecorder()
	r.d.WaitsAtMost = time.Minute
	settles := r.gate("settles")
	r.d.Take(inTurn("one", "settles", Settling), inTurn("shows", "shows", Showing), inTurn("goes", "first", Showing))
	r.d.Take(job("goes", "latest", Way{Merges: true, OnlyLatest: true, Turn: Acting}))
	if dropped := r.d.Drop("goes"); len(dropped) != 1 || label(dropped[0]) != "latest" {
		t.Fatalf("dropped %+v", dropped)
	}
	close(settles)
	r.d.Wait()
	if ran, _ := r.got(); !slices.Equal(ran, []string{"settles", "shows"}) {
		t.Fatalf("ran %q", ran)
	}
}

func TestWhatJustCameStillWaitsWhenSomethingBesideItHasWaitedEnough(t *testing.T) {
	r := newRecorder()
	r.d.WaitsAtMost = time.Minute
	shows, settles := r.gate("shows"), r.gate("settles")
	r.d.Take(inTurn("shows", "shows", Showing))
	r.d.Take(inTurn("one", "settles", Settling))
	long := inTurn("long", "waited long", Acting)
	long.waitsUntil = time.Now().Add(-time.Second)
	r.d.Take(long, inTurn("fresh", "just came", Acting))
	close(shows)
	waitFor(t, func() bool { ran, _ := r.got(); return slices.Contains(ran, "waited long") })
	if ran, _ := r.got(); !slices.Equal(ran, []string{"shows", "waited long"}) {
		t.Fatalf("ran %q while a controller hadn't finished", ran)
	}
	close(settles)
	r.d.Wait()
	if ran, _ := r.got(); !slices.Equal(ran, []string{"shows", "waited long", "settles", "just came"}) {
		t.Fatalf("ran %q", ran)
	}
}

func TestAHookNothingGoesOnWithIsForgottenHoweverItEnded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		finishes := make(chan struct{})
		var gone atomic.Bool
		d := &Dispatcher{}
		d.Hook = func(name string) *Hook {
			if gone.Load() {
				return nil
			}
			return NewHook(name, wayIn, func(_ context.Context, j Job) error {
				switch label(j) {
				case "again":
					j.Again(time.Second)
				case "settles":
					<-finishes
				}
				return nil
			})
		}
		d.Take(inTurn("dropped before its next try", "again", Anytime), inTurn("gone before its next try", "again", Anytime))
		d.Take(inTurn("one", "settles", Settling))
		d.Take(inTurn("dropped before its turn", "shows", Showing))
		synctest.Wait()
		d.Drop("dropped before its next try")
		d.Drop("dropped before its turn")
		gone.Store(true)
		time.Sleep(2 * time.Second)
		close(finishes)
		d.Wait()
		d.Close()
		d.Take(inTurn("came after the last", "shows", Showing))
		if len(d.targets) > 0 {
			t.Fatalf("still kept: %v", slices.Collect(maps.Keys(d.targets)))
		}
	})
}

func TestAHookThatHangsHoldsTheLaterTurnsBackOnce(t *testing.T) {
	r := newRecorder()
	r.d.WaitsAtMost = 100 * time.Millisecond
	stuck := r.gate("stuck")
	r.d.Take(inTurn("one", "stuck", Settling), inTurn("shows", "first", Showing))
	began := time.Now()
	waitFor(t, func() bool { ran, _ := r.got(); return slices.Equal(ran, []string{"first"}) })
	if waited := time.Since(began); waited < 80*time.Millisecond {
		t.Fatalf("it didn't wait: %s", waited)
	}
	began = time.Now()
	r.d.Take(inTurn("shows", "second", Showing))
	waitFor(t, func() bool { ran, _ := r.got(); return slices.Equal(ran, []string{"first", "second"}) })
	if waited := time.Since(began); waited > 80*time.Millisecond {
		t.Fatalf("it waited for the one that hangs again: %s", waited)
	}
	close(stuck)
	r.d.Wait()
}

func TestASteadyStreamOfChangesHoldsTheLaterTurnsBackForNoLongerThanTheLimit(t *testing.T) {
	r := newRecorder()
	r.d.WaitsAtMost = 100 * time.Millisecond
	r.also = func(id string) {
		if strings.HasPrefix(id, "settles") {
			time.Sleep(3 * time.Millisecond)
		}
	}
	for i, began := 0, time.Now(); time.Since(began) < 550*time.Millisecond; time.Sleep(time.Millisecond) {
		i++
		r.d.Take(inTurn("one", "settles "+strconv.Itoa(i), Settling), inTurn("shows", "shows "+strconv.Itoa(i), Showing))
	}
	r.d.Wait()
	ran, _ := r.got()
	shown := len(slices.DeleteFunc(ran, func(id string) bool { return id[0:5] != "shows" }))
	if shown < 4 || shown > 40 {
		t.Fatalf("shown %d times in 550ms", shown)
	}
}

func TestWhatAChangeSetsOffWaitsOnceForNoLongerThanTheLimitHoweverManyStepsItHas(t *testing.T) {
	const steps, limit = 6, 100 * time.Millisecond
	d := &Dispatcher{WaitsAtMost: limit}
	var changes atomic.Int64
	settles := func(name string) Job { return inTurn(name, strconv.FormatInt(changes.Add(1), 10), Settling) }
	step := func(n int) Job {
		return job("step "+strconv.Itoa(n), "shows", Way{Merges: true, Turn: Showing, Step: n})
	}
	var over atomic.Bool
	shown := make(chan time.Time, 1)
	d.Hook = func(name string) *Hook {
		var at int
		if n, isAStep := strings.CutPrefix(name, "step "); isAStep {
			at, _ = strconv.Atoi(n)
		}
		return NewHook(name, func(occurrence.Actual) Way {
			if at > 0 {
				return Way{Merges: true, Turn: Showing, Step: at}
			}
			return Way{Merges: true, Turn: Settling}
		}, func(ctx context.Context, _ Job) error {
			switch {
			case at == 0:
				time.Sleep(time.Millisecond)
				if !over.Load() {
					d.Take(settles(name))
				}
			case d.HasToWaitAfterAll(ctx):
			case at == steps:
				shown <- time.Now()
			default:
				d.SetOff(ctx, step(at+1))
			}
			return nil
		})
	}
	t.Cleanup(func() { over.Store(true); d.Wait() })
	d.Take(settles("one"), settles("another"))
	for range 3 {
		for seen := changes.Load(); changes.Load() < seen+6; {
			time.Sleep(time.Millisecond)
		}
		began := time.Now()
		d.Take(step(1))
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

func TestNothingActsWhileTheGraphIsBuiltUnlessWhatBuildsItHangs(t *testing.T) {
	r := newRecorder()
	r.d.WaitsAtMost = 10 * time.Millisecond
	r.also = func(id string) {
		if id == "builds" {
			r.d.Take(inTurn("another", "builds the rest", Building))
		}
	}
	others := func() []Job {
		return []Job{inTurn("sensor", "reads", Anytime), inTurn("controller", "settles", Settling), inTurn("actuator", "acts", Acting), job("run", "runs", beside)}
	}
	built, stuck := r.gate("builds"), r.gate("stuck")
	r.d.Take(append(others(), inTurn("one", "builds", Building))...)
	time.Sleep(50 * time.Millisecond)
	if ran, _ := r.got(); len(ran) > 0 {
		t.Fatalf("ran %q as the graph was built", ran)
	}
	close(built)
	r.d.Wait()
	if ran, _ := r.got(); len(ran) != 6 || !slices.Equal(ran[:2], []string{"builds", "builds the rest"}) {
		t.Fatalf("ran %q", ran)
	}
	r.d.Take(append(others(), job("one", "stuck", Way{Merges: true, Turn: Building, AtMost: 200 * time.Millisecond}))...)
	waitFor(t, func() bool { ran, _ := r.got(); return len(ran) == 10 })
	close(stuck)
	r.d.Wait()
}

func TestWhoAwaitsWhatFollowsIsPassedOnOnceHoweverJobsMerge(t *testing.T) {
	d := &Dispatcher{}
	both := func(round int) []Job {
		return []Job{inTurn("one", strconv.Itoa(round), Settling), inTurn("another", strconv.Itoa(round), Settling)}
	}
	var mu sync.Mutex
	const rounds = 45
	var runs, most int
	d.Hook = func(name string) *Hook {
		return NewHook(name, wayIn, func(ctx context.Context, j Job) error {
			mu.Lock()
			runs, most = runs+1, max(most, len(j.awaited))
			round := runs
			mu.Unlock()
			if round < rounds {
				d.AwaitingWhatFollows(ctx, both(round)...)
			}
			return nil
		})
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := d.AwaitingWhatFollows(ctx, both(0)...)(ctx); err != nil || runs < rounds || most > 2*runs {
		t.Fatalf("%v: %d runs, with up to %d awaiting one", err, runs, most)
	}
}

func TestACauseIsOverOnceNothingItSetOffIsLeftHoweverItEnded(t *testing.T) {
	r := newRecorder()
	sets := func(why string, jobs ...Job) Cause {
		c := r.d.NewCause(why, inTurn("remembers", why+" is over", Anytime))
		for i := range jobs {
			jobs[i] = jobs[i].CausedBy(c)
		}
		r.d.Take(jobs...)
		return c
	}
	thatAreOver := func(ran []string) (over []string) {
		for _, each := range ran {
			for one := range strings.SplitSeq(each, "+") {
				if why, is := strings.CutSuffix(one, " is over"); is {
					over = append(over, why)
				}
			}
		}
		return slices.Sorted(slices.Values(over))
	}
	areOver := func(is ...string) func() bool {
		return func() bool { ran, _ := r.got(); return slices.Equal(thatAreOver(ran), is) }
	}
	hangs, runs := r.gate("hangs"), r.gate("first")
	r.d.WaitsAtMost = time.Minute
	r.d.Take(inTurn("another", "hangs", Settling))
	dropped := sets("dropped", inTurn("deleted", "held", Showing))
	if dropped.IsOver() {
		t.Fatal("it's over while what it set off is held")
	}
	r.d.Drop("deleted")
	waitFor(t, areOver("dropped"))
	r.d.Take(inTurn("busy", "first", Anytime))
	sets("merged", inTurn("busy", "second", Anytime))
	sets("merged too", inTurn("busy", "third", Anytime))
	close(runs)
	waitFor(t, areOver("dropped", "merged", "merged too"))
	sets("held as it closes", inTurn("shows", "held", Showing))
	go func() { waitFor(t, areOver("dropped", "held as it closes", "merged", "merged too")); close(hangs) }()
	r.d.Close()
	if late := sets("came too late", inTurn("shows", "late", Showing)); !late.IsOver() {
		t.Error("what came too late isn't over")
	}
	r.d.Wait()
	ran, _ := r.got()
	if ran = slices.DeleteFunc(ran, func(one string) bool { return strings.HasSuffix(one, " is over") }); !slices.Equal(ran, []string{"first", "second+third", "held", "hangs"}) {
		t.Fatalf("ran %q", ran)
	}
}

func TestWhatAJobAlreadyRunningSetsOffIsAwaitedByWhoeverComesMeanwhile(t *testing.T) {
	d := &Dispatcher{}
	runs, goesOn := make(chan struct{}), make(chan struct{})
	var first sync.Once
	var followed atomic.Bool
	d.Hook = func(name string) *Hook {
		return NewHook(name, wayIn, func(ctx context.Context, _ Job) error {
			if name == "follows" {
				time.Sleep(30 * time.Millisecond)
				followed.Store(true)
				return nil
			}
			first.Do(func() {
				close(runs)
				<-goesOn
				d.AwaitingWhatFollows(ctx, inTurn("follows", "follows", Settling))
			})
			return nil
		})
	}
	d.Take(inTurn("settles", "first", Settling))
	<-runs
	ended := d.AwaitingWhatFollows(t.Context(), inTurn("settles", "second", Settling))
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
		r.d.StuckOrNot = func(hook string) { mu.Lock(); defer mu.Unlock(); stuck = append(stuck, r.d.IsStuck(hook)) }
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
		builds, hangs := r.gate("builds"), r.gate("hangs")
		r.d.Take(inTurn("one", "builds", Building))
		way := Way{Merges: true, Turn: Anytime, AtMost: 3 * time.Minute}
		command := ended(r.d.AwaitingWhatFollows(t.Context(), job("hook", "hangs", way)))
		asks := ended(r.d.Awaiting(t.Context(), job("hook", "hangs", way)))
		time.Sleep(50 * time.Second)
		close(builds)
		synctest.Wait()
		behind := ended(r.d.Awaiting(t.Context(), job("hook", "waits behind it", way)))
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
		if err := r.d.Awaiting(t.Context(), job("hook", "comes later", way))(t.Context()); !errors.Is(err, ErrStuck) || time.Since(began) != 3*time.Minute+51*time.Second {
			t.Fatalf("whoever asks once it's stuck waits until %s: %v", time.Since(began), err)
		}
		close(hangs)
		r.d.Wait()
		after(4*time.Minute, "once it finished", true, false)
	})
}

package dispatch

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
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

func TestAHookThatHangsHoldsTheLaterTurnsBackOnceAndIsSaidToHang(t *testing.T) {
	r := newRecorder()
	r.d.WaitsAtMost, r.d.HangsAfter = 100*time.Millisecond, 150*time.Millisecond
	var mu sync.Mutex
	var said []bool
	r.d.Hangs = func(_ string, does bool) {
		mu.Lock()
		defer mu.Unlock()
		said = append(said, does)
	}
	hangs := func() []bool { mu.Lock(); defer mu.Unlock(); return slices.Clone(said) }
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
	waitFor(t, func() bool { return slices.Equal(hangs(), []bool{true}) })
	close(stuck)
	waitFor(t, func() bool { return slices.Equal(hangs(), []bool{true, false}) })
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
	r.d.WaitsAtMost, r.d.HangsAfter = 10*time.Millisecond, 200*time.Millisecond
	r.d.Hangs = func(string, bool) {}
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
	r.d.Take(append(others(), inTurn("one", "stuck", Building))...)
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

func TestAHookThatHangsHoldsUpNobodyWhoWaitsForWhatFollows(t *testing.T) {
	d := &Dispatcher{HangsAfter: 50 * time.Millisecond}
	runs, goesOn := make(chan struct{}), make(chan struct{})
	once := sync.OnceFunc(func() { close(runs) })
	d.Hook = func(name string) *Hook {
		return NewHook(name, wayIn, func(context.Context, Job) error { once(); <-goesOn; return nil })
	}
	t.Cleanup(func() { close(goesOn); d.Wait() })
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for _, turn := range []Turn{Anytime, Settling, Acting} {
		name := "hangs in turn " + strconv.Itoa(int(turn))
		first := d.AwaitingWhatFollows(t.Context(), inTurn(name, "first", turn))
		<-runs
		second := d.AwaitingWhatFollows(t.Context(), inTurn(name, "second", turn))
		if one, two := first(ctx), second(ctx); !errors.Is(one, ErrHangs) || !errors.Is(two, ErrHangs) {
			t.Fatalf("%s, and who waited got %v, and who came meanwhile %v", name, one, two)
		}
		began := time.Now()
		if err := d.AwaitingWhatFollows(t.Context(), inTurn(name, "third", turn))(ctx); !errors.Is(err, ErrHangs) || time.Since(began) > 40*time.Millisecond {
			t.Fatalf("%s, and who came once it was known to waited %s: %v", name, time.Since(began), err)
		}
	}
}

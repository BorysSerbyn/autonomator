package looper_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/loopertest"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/passing"
)

const (
	warmth looper.Stream[int] = "warmth"

	comfort = 20
)

type house struct {
	looper.Node
	looper.App
	rooms   looper.Value[[]string]
	also    func(h *house)
	heaters map[string]*atomic.Int32
	shown   chan string
}

func (*house) Key() string { return "house" }

func (h *house) Implies() (says desired.Says) {
	if rooms := h.rooms.Load(); rooms != nil {
		says.Implies = *rooms
	}
	return says
}

func (h *house) Tend() {
	if h.also != nil {
		h.also(h)
	}
}

type room struct {
	looper.Node
	name   string
	of     *house
	is     looper.Value[int]
	heated looper.NamedValue[bool]
}

func (r *room) Key() string             { return r.name }
func (*room) BelowTheApp() looper.Place { return 1 }
func isCold(warm *int) bool             { return warm != nil && *warm < comfort }

func (r *room) Tend() {
	its := warmth.Only(r.name, nil).About(r)
	looper.Sensor(r, looper.Does("read how warm the "+r.name+" is"), func(_ context.Context, by looper.Fired) (looper.Change[*room], error) {
		read := warmth.In(by)
		if len(read) == 0 {
			return nil, nil
		}
		return func(w looper.Write, r *room) error { return r.is.Holds(w, read[len(read)-1]) }, nil
	}, its)
	looper.Decides(r, looper.Goal{What: "whether to heat it", Decides: looper.Does("decide whether to heat the " + r.name)}, evaluating.Of1(&r.is, isCold), &r.heated)
	looper.Actuator(r, looper.Does("heat the "+r.name), looper.Pace{}, func() looper.Job {
		heats := int32(0)
		if on := r.heated.Load(); on != nil && *on {
			heats = 1
		}
		if r.of.heaters[r.name].Load() == heats {
			return looper.Job{}
		}
		return looper.Do(func(context.Context) error { r.of.heaters[r.name].Store(heats); return nil })
	}, looper.ChangeToWhatIts(r, &r.heated))
	says := looper.Evaluator(r, "how it is", evaluating.Of1(&r.is, func(warm *int) string {
		if warm == nil {
			return "unknown"
		}
		return fmt.Sprint(*warm)
	}))
	looper.Reporter(r, looper.Does("show how warm the "+r.name+" is"), func(is evaluating.Moved[string], _ []passing.Change) (does func()) {
		return func() { r.of.shown <- r.name + ": " + is.Is }
	}, looper.OutputOf(says))
}

func built(t *testing.T, h *house) *looper.Loop {
	t.Helper()
	h.heaters, h.shown = map[string]*atomic.Int32{"kitchen": {}, "attic": {}}, make(chan string, 100)
	l := looper.New(looper.Kinds{
		Made: func(name string, _ bool) (how string, makes func(looper.Write) looper.Thing) {
			return "a room", func(looper.Write) looper.Thing { return &room{name: name, of: h} }
		},
		Why:     error.Error,
		InAWord: func(any) string { return "" },
		Log:     t.Logf,
	})
	if err := l.Holds(h); err != nil {
		t.Fatal(err)
	}
	return l
}

func begun(t *testing.T, h *house) *looper.Loop {
	t.Helper()
	l := built(t, h)
	settled, err := l.Begins(t.Context())
	if err = errors.Join(err, settled(t.Context())); err != nil {
		t.Fatal(err)
	}
	l.Going.Wait()
	return l
}

func (h *house) has(t *testing.T, l *looper.Loop, rooms ...string) {
	t.Helper()
	settled, err := l.WriteAndFollow(t.Context(), func(w looper.Write) error { return h.rooms.Holds(w, rooms) })
	if err = errors.Join(err, settled(t.Context())); err != nil {
		t.Fatal(err)
	}
}

func (h *house) reads(t *testing.T, l *looper.Loop, in string, warm int) {
	t.Helper()
	if err := l.Follows(t.Context(), looper.Event{Stream: string(warmth), About: in, Says: warm})(t.Context()); err != nil {
		t.Fatal(err)
	}
	l.Going.Wait()
}

func TestALoopClosesAndWhatItsOfComesAndGoes(t *testing.T) {
	h := &house{}
	l := begun(t, h)
	h.has(t, l, "kitchen", "attic")
	l.Going.Wait()
	h.reads(t, l, "kitchen", 15)
	if h.heaters["kitchen"].Load() != 1 || h.heaters["attic"].Load() != 0 {
		t.Errorf("the kitchen is cold, and it's heated: %d, the attic: %d", h.heaters["kitchen"].Load(), h.heaters["attic"].Load())
	}
	h.reads(t, l, "kitchen", 21)
	if h.heaters["kitchen"].Load() != 0 {
		t.Error("the kitchen is warm, and still heated")
	}
	h.has(t, l, "attic")
	l.Going.Wait()
	h.reads(t, l, "kitchen", 10)
	if l.At("kitchen") != nil || h.heaters["kitchen"].Load() != 0 {
		t.Error("there's no kitchen any more, and it's heated")
	}
	close(h.shown)
	var shown []string
	for is := range h.shown {
		shown = append(shown, is)
	}
	slices.Sort(shown)
	if want := []string{"attic: unknown", "kitchen: 15", "kitchen: 21", "kitchen: unknown"}; !slices.Equal(shown, want) {
		t.Errorf("shown: %q", shown)
	}
	if differ := loopertest.Inside(l).Differ(); len(differ) > 0 {
		t.Errorf("lists that don't match the triggers: %q", differ)
	}
}

func TestAHookThatChangesAnotherThingFailsAndChangesNothing(t *testing.T) {
	h := &house{}
	l := begun(t, h)
	h.has(t, l, "kitchen", "attic")
	kitchen, attic := l.At("kitchen").(*room), l.At("attic").(*room)
	oversteps := looper.Sensor(kitchen, looper.Does("overstep"), func(context.Context, looper.Fired) (looper.Change[*room], error) {
		return func(w looper.Write, _ *room) error {
			_ = kitchen.is.Holds(w, 4)
			attic.is.Store(w, new(5))
			_ = kitchen.is.Holds(w, 6)
			w.Tells(warmth.Saying(7)...)
			return nil
		}, nil
	})
	err := loopertest.Inside(l).Fires(t.Context(), oversteps)(t.Context())
	if !errors.As(err, new(looper.NotItsOwn)) || oversteps.Failed() == "" || attic.is.Load() != nil || kitchen.is.Load() != nil {
		t.Errorf("it ended with %v, and is said to have failed: %q", err, oversteps.Failed())
	}
}

func TestAnActuatorRunsAtItsPace(t *testing.T) {
	broke := errors.New("broke")
	type step struct {
		request string
		after   time.Duration
		fails   error
		runs    int
		failed  bool
		idle    bool
	}
	for name, c := range map[string]struct {
		pace  looper.Pace
		steps []step
	}{
		"a failure is tried again after its wait, or at the next trigger": {looper.Pace{RetryAfter: 5 * time.Minute}, []step{
			{fails: broke, runs: 1, failed: true}, {after: time.Minute, fails: broke, runs: 2, failed: true}, {after: 4 * time.Minute, fails: broke, runs: 3, failed: true},
			{after: 6 * time.Minute, runs: 5}, {after: time.Hour, runs: 6}}},
		"with no wait of its own, a failure is over until the next trigger": {looper.Pace{}, []step{
			{fails: broke, runs: 1, failed: true}, {after: time.Hour, runs: 2}}},
		"with nothing left to do, a failure is over": {looper.Pace{}, []step{
			{fails: broke, runs: 1, failed: true}, {idle: true, runs: 1}}},
		"a request is acted on once, and its failure stands until the next": {looper.Pace{}, []step{
			{request: "first", fails: broke, runs: 1, failed: true}, {request: "first", after: time.Second, runs: 1, failed: true}, {request: "first", after: time.Hour, runs: 1, failed: true},
			{request: "second", runs: 2}, {request: "second", after: time.Hour, runs: 2}}},
		"it acts no oftener than it says": {looper.Pace{AtMostEvery: time.Second}, []step{
			{runs: 1}, {after: 100 * time.Millisecond, runs: 1}, {after: 100 * time.Millisecond, runs: 1}, {after: time.Second, runs: 2}, {after: time.Minute, runs: 4}}},
		"a trigger with nothing to do delays nothing": {looper.Pace{AtMostEvery: time.Second}, []step{
			{runs: 1}, {after: time.Minute, idle: true, runs: 1}, {after: 100 * time.Millisecond, runs: 2}}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var now atomic.Pointer[step]
				var runs atomic.Int32
				var tries *looper.Hook
				l := built(t, &house{also: func(h *house) {
					tries = looper.Actuator(h, looper.Does("try"), c.pace, func() looper.Job {
						if now.Load().idle {
							return looper.Job{}
						}
						return looper.Do(func(context.Context) error { runs.Add(1); return now.Load().fails }).OnceFor(now.Load().request)
					}, looper.ChangeTo(h))
				}})
				ctx, cancel := context.WithCancel(t.Context())
				l.RunsUnder(ctx)
				for i, s := range c.steps {
					time.Sleep(s.after)
					synctest.Wait()
					now.Store(&s)
					loopertest.Inside(l).Fires(ctx, tries)
					synctest.Wait()
					if runs := int(runs.Load()); runs != s.runs {
						t.Errorf("step %d: %d runs, not %d", i, runs, s.runs)
					}
					if (tries.Failed() != "") != s.failed {
						t.Errorf("step %d: failed %v, not %v", i, tries.Failed(), s.failed)
					}
				}
				cancel()
				l.Going.Wait()
			})
		})
	}
}

func TestAnActuatorFiredWhileItsJobRunsDecidesAgainAfterwardsAndDoesNothingTwice(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var wanted, is, runs atomic.Int32
		goesOn := make(chan struct{})
		var tries *looper.Hook
		l := built(t, &house{also: func(h *house) {
			tries = looper.Actuator(h, looper.Does("try"), looper.Pace{}, func() looper.Job {
				to := wanted.Load()
				if is.Load() == to {
					return looper.Job{}
				}
				return looper.Do(func(context.Context) error { runs.Add(1); <-goesOn; is.Store(to); return nil })
			}, looper.ChangeTo(h))
		}})
		fires := func(to int32) {
			wanted.Store(to)
			loopertest.Inside(l).Fires(t.Context(), tries)
			synctest.Wait()
		}
		done := func(times int32) {
			t.Helper()
			goesOn <- struct{}{}
			synctest.Wait()
			if runs.Load() != times {
				t.Fatalf("it did its job %d times, not %d", runs.Load(), times)
			}
		}
		fires(1)
		fires(1)
		fires(1)
		done(1)
		fires(2)
		fires(3)
		done(3)
		done(3)
		if is.Load() != 3 {
			t.Fatalf("it's left at %d", is.Load())
		}
	})
}

func TestAHooksRunCountsOnlyWhenItChangedSomethingOrFailed(t *testing.T) {
	var found looper.Change[*house]
	var failure error
	var tries *looper.Hook
	l := built(t, &house{also: func(h *house) {
		tries = looper.Sensor(h, looper.Does("try"), func(context.Context, looper.Fired) (looper.Change[*house], error) { return found, failure })
	}})
	ran := func(counts bool, failed string) {
		t.Helper()
		before := tries.LastRan()
		_ = loopertest.Inside(l).Fires(t.Context(), tries)(t.Context())
		if tries.LastRan().After(before) != counts || tries.Failed() != failed {
			t.Fatalf("it ran at %s, then at %s, and it failed: %q", before, tries.LastRan(), tries.Failed())
		}
	}
	ran(false, "")
	failure = errors.New("couldn't")
	ran(true, "couldn't")
	failure = nil
	ran(true, "")
	ran(false, "")
	found = func(w looper.Write, h *house) error { return h.rooms.Holds(w, nil) }
	ran(true, "")
}

func TestAHookIsSetOffByEachOfItsTriggersWhileItsInForce(t *testing.T) {
	var itsOn looper.Value[bool]
	l := built(t, &house{also: func(h *house) {
		on := evaluating.Of1(&itsOn, func(on *bool) bool { return on != nil })
		looper.Sensor(h, looper.Does("try"), func(context.Context, looper.Fired) (looper.Change[*house], error) { return nil, nil },
			looper.Stream[string]("mail").Any(), looper.Stream[string]("news").Only("sports", func(_ string, about string) bool { return about == "sports" }).OnlyWhile(on))
	}})
	sets := func(stream, says string) bool {
		return len(loopertest.Inside(l).WhoHears(looper.Event{Stream: stream, Says: says})) > 0
	}
	if !sets("mail", "") || sets("elsewhere", "") || sets("news", "sports") {
		t.Fatal("it isn't set off by just the triggers in force")
	}
	if itsOn.Starts(new(true)); !sets("news", "sports") || sets("news", "weather") || !sets("mail", "") {
		t.Fatal("it isn't set off by the events it wants of one that came into force, beside the others")
	}
}

func TestListsThatCouldntBeRenewedAreOnceTheyCan(t *testing.T) {
	circles, piece := false, looper.PartOf("house", "whether it goes in a circle")
	h := &house{also: func(h *house) {
		var other *evaluating.Output[int]
		one := looper.Evaluator(h, "one", evaluating.Of1(evaluating.Each(evaluating.State(piece, func() bool { return circles }), func(so bool) (each []evaluating.Input[int]) {
			if so {
				each = append(each, other)
			}
			return each
		}), func(all []int) int { return len(all) }))
		other = looper.Evaluator(h, "other", evaluating.Of1(one, func(is int) int { return is }))
	}}
	l := begun(t, h)
	for _, so := range []bool{true, false} {
		_, err := l.WriteAndFollow(t.Context(), func(looper.Write) error { circles = so; l.Moved(piece); return nil })
		if err != nil {
			t.Fatal(err)
		}
		l.Going.Wait()
		failed := slices.ContainsFunc(slices.Collect(l.Hooks()), func(hook *looper.Hook) bool { return strings.Contains(hook.Failed(), "listens to itself") })
		if differ := loopertest.Inside(l).Differ(); failed != so || (len(differ) > 0) != so {
			t.Fatalf("in a circle %v: it failed %t, lists that don't match: %q", so, failed, differ)
		}
	}
}

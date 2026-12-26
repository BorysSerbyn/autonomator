package dispatch

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type recorder struct {
	d       *Dispatcher
	mu      sync.Mutex
	ran     []string
	started []string
	missed  []string
	gates   map[string]chan struct{}
}

func newRecorder() *recorder {
	r := &recorder{gates: map[string]chan struct{}{}}
	r.d = &Dispatcher{
		Run: func(ctx context.Context, d Due) error {
			r.mu.Lock()
			g := r.gates[label(d)]
			r.started = append(r.started, label(d))
			r.mu.Unlock()
			if g != nil {
				select {
				case <-g:
				case <-ctx.Done():
					return context.Cause(ctx)
				}
			}
			r.mu.Lock()
			r.ran = append(r.ran, label(d))
			r.mu.Unlock()
			return nil
		},
		Missed: func(d Due, _ time.Duration) {
			r.mu.Lock()
			r.missed = append(r.missed, label(d))
			r.mu.Unlock()
		},
	}
	return r
}

func (r *recorder) gate(id string) chan struct{} {
	r.mu.Lock()
	defer r.mu.Unlock()
	g := make(chan struct{})
	r.gates[id] = g
	return g
}

func (r *recorder) got() ([]string, []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.ran), slices.Clone(r.missed)
}

func label(d Due) string {
	var ids []string
	for _, e := range d.Occurrence.Observed() {
		ids = append(ids, e.ID)
	}
	return strings.Join(ids, "+")
}

func due(hook, id string, parallel bool) Due {
	ev := occurrence.Observed{ID: id, Type: "t", Stream: "w", At: time.Now()}
	return Due{Occurrence: occurrence.Of(hook, occurrence.OnEvent, ev), Staleness: time.Hour, Parallel: parallel}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatal("timed out")
}

func TestOneRunPerTargetInOrder(t *testing.T) {
	r := newRecorder()
	ctx := context.Background()
	g := r.gate("a1")
	r.d.Submit(ctx, due("a", "a1", true))
	r.d.Submit(ctx, due("a", "a2", true))
	r.d.Submit(ctx, due("a", "a3", true))
	if !r.d.Busy("a") {
		t.Fatal("a isn't busy while it runs")
	}
	if ran, _ := r.got(); len(ran) != 0 {
		t.Fatalf("ran before the first finished: %v", ran)
	}
	close(g)
	waitFor(t, func() bool { ran, _ := r.got(); return len(ran) == 3 })
	r.d.Wait()
	if ran, _ := r.got(); !slices.Equal(ran, []string{"a1", "a2", "a3"}) {
		t.Fatalf("ran %v", ran)
	}
	if r.d.Busy("a") {
		t.Fatal("a is still busy")
	}
}

func TestQueueAndParallel(t *testing.T) {
	r := newRecorder()
	ctx := context.Background()
	var queued []string
	var qmu sync.Mutex
	r.d.Queued = func(d Due) { qmu.Lock(); queued = append(queued, d.Hook()); qmu.Unlock() }
	g := r.gate("first")
	r.d.Submit(ctx, due("first", "first", false))
	waitFor(t, func() bool { r.mu.Lock(); defer r.mu.Unlock(); return slices.Contains(r.started, "first") })
	loose := due("loose", "loose", false)
	loose.Staleness = 2 * time.Hour
	tight := due("tight", "tight", false)
	tight.Staleness = time.Minute
	r.d.Submit(ctx, loose)
	r.d.Submit(ctx, tight)
	r.d.Submit(ctx, due("side", "side", true))
	waitFor(t, func() bool { ran, _ := r.got(); return slices.Contains(ran, "side") })
	if ran, _ := r.got(); slices.Contains(ran, "tight") || slices.Contains(ran, "loose") {
		t.Fatalf("queued runs didn't wait their turn: %v", ran)
	}
	close(g)
	r.d.Wait()
	if ran, _ := r.got(); !slices.Equal(ran, []string{"side", "first", "tight", "loose"}) {
		t.Fatalf("ran %v", ran)
	}
	qmu.Lock()
	defer qmu.Unlock()
	if !slices.Equal(queued, []string{"loose", "tight"}) {
		t.Fatalf("queued %v", queued)
	}
}

func TestPendingCapAndDrop(t *testing.T) {
	r := newRecorder()
	ctx := context.Background()
	g := r.gate("first")
	r.d.Submit(ctx, due("a", "first", true))
	for i := 0; i < MaxPending+2; i++ {
		r.d.Submit(ctx, due("a", "more", true))
	}
	if _, missed := r.got(); len(missed) != 2 {
		t.Fatalf("missed %d, want 2", len(missed))
	}
	if dropped := r.d.Drop("a"); len(dropped) != MaxPending || label(dropped[0]) != "more" {
		t.Fatalf("dropped %d, want the %d waiting behind the running one", len(dropped), MaxPending)
	}
	close(g)
	r.d.Wait()
	if ran, _ := r.got(); !slices.Equal(ran, []string{"first"}) {
		t.Fatalf("what waited still ran after Drop: %v", ran)
	}

	r2 := newRecorder()
	g2 := r2.gate("x")
	r2.d.Submit(ctx, due("x", "x", false))
	waitFor(t, func() bool { r2.mu.Lock(); defer r2.mu.Unlock(); return slices.Contains(r2.started, "x") })
	r2.d.Submit(ctx, due("y", "y", false))
	if d := r2.d.Drop("y"); len(d) != 1 || label(d[0]) != "y" || d[0].QueuedAt == nil {
		t.Fatalf("dropped %+v", d)
	}
	close(g2)
	r2.d.Wait()
	if ran, _ := r2.got(); !slices.Equal(ran, []string{"x"}) {
		t.Fatalf("ran %v", ran)
	}
}

func TestWaitingListsOnlyWhatHasADueNotRunYet(t *testing.T) {
	r := newRecorder()
	ctx := context.Background()
	g := r.gate("first")
	r.d.Submit(ctx, due("a", "first", false))
	waitFor(t, func() bool { r.mu.Lock(); defer r.mu.Unlock(); return slices.Contains(r.started, "first") })
	if w := r.d.Waiting(); len(w) != 0 {
		t.Fatalf("a run already going is waiting: %v", w)
	}
	r.d.Submit(ctx, due("a", "more", true))
	r.d.Submit(ctx, due("b", "b", false))
	if w := r.d.Waiting(); !slices.Equal(w, []string{"a", "b"}) {
		t.Fatalf("waiting %v, want [a b]", w)
	}
	close(g)
	r.d.Wait()
	if w := r.d.Waiting(); len(w) != 0 {
		t.Fatalf("still waiting once all ran: %v", w)
	}
}

func TestSubmitAll(t *testing.T) {
	r := newRecorder()
	var queued []string
	var qmu sync.Mutex
	r.d.Queued = func(d Due) { qmu.Lock(); queued = append(queued, d.Hook()); qmu.Unlock() }
	g := r.gate("tight")
	loose := due("loose", "loose", false)
	loose.Staleness = 2 * time.Hour
	tight := due("tight", "tight", false)
	tight.Staleness = time.Minute
	r.d.SubmitAll(context.Background(), []Due{tight, due("mid", "mid", false), loose})
	qmu.Lock()
	got := slices.Clone(queued)
	qmu.Unlock()
	if !slices.Equal(got, []string{"mid", "loose"}) {
		t.Fatalf("queued %v", got)
	}
	close(g)
	r.d.Wait()
	if ran, _ := r.got(); !slices.Equal(ran, []string{"tight", "mid", "loose"}) {
		t.Fatalf("ran %v", ran)
	}
}

func TestWhatGoesStaleSoonestGoesFirst(t *testing.T) {
	r := newRecorder()
	ctx := context.Background()
	g := r.gate("first")
	r.d.Submit(ctx, due("first", "first", false))
	waitFor(t, func() bool { r.mu.Lock(); defer r.mu.Unlock(); return slices.Contains(r.started, "first") })
	waited := due("routine", "routine", false)
	waited.Occurrence = occurrence.Of("routine", occurrence.OnEvent, occurrence.Observed{ID: "routine", At: time.Now().Add(-55 * time.Minute)})
	r.d.Submit(ctx, waited)
	tight := due("hook", "hook", false)
	tight.Staleness = 10 * time.Minute
	r.d.Submit(ctx, tight)
	close(g)
	r.d.Wait()
	if ran, _ := r.got(); !slices.Equal(ran, []string{"first", "routine", "hook"}) {
		t.Fatalf("ran %v", ran)
	}
}

func TestAnEventDatedAheadDoesntWaitBehindEverything(t *testing.T) {
	r := newRecorder()
	ctx := context.Background()
	g := r.gate("first")
	r.d.Submit(ctx, due("first", "first", false))
	waitFor(t, func() bool { r.mu.Lock(); defer r.mu.Unlock(); return slices.Contains(r.started, "first") })
	waited := due("routine", "routine", false)
	waited.Occurrence = occurrence.Of("routine", occurrence.OnEvent, occurrence.Observed{ID: "routine", At: time.Now().Add(-45 * time.Minute)})
	r.d.Submit(ctx, waited)
	ahead := due("hook", "ahead", false)
	ahead.Staleness = 10 * time.Minute
	ahead.Occurrence = occurrence.Of("hook", occurrence.OnEvent,
		occurrence.Observed{ID: "ahead", Type: "t", Stream: "w", At: time.Now().Add(time.Hour)},
		occurrence.Observed{ID: "later", Type: "t", Stream: "w", At: time.Now().Add(2 * time.Hour)})
	r.d.Submit(ctx, ahead)
	close(g)
	r.d.Wait()
	if ran, _ := r.got(); !slices.Equal(ran, []string{"first", "ahead+later", "routine"}) {
		t.Fatalf("ran %v", ran)
	}
}

func TestAskingABusyHookTwiceMoreRunsItOnceMore(t *testing.T) {
	r := newRecorder()
	ctx := context.Background()
	asked := func() Due {
		return Due{Occurrence: occurrence.At("g", occurrence.Manual, time.Now()), Staleness: time.Minute, Parallel: true, Batch: true}
	}
	g := r.gate("")
	r.d.Submit(ctx, asked())
	waitFor(t, func() bool { r.mu.Lock(); defer r.mu.Unlock(); return len(r.started) == 1 })
	r.d.Submit(ctx, asked())
	r.d.Submit(ctx, asked())
	r.mu.Lock()
	delete(r.gates, "")
	r.mu.Unlock()
	close(g)
	r.d.Wait()
	if ran, missed := r.got(); len(ran) != 2 || len(missed) != 0 {
		t.Fatalf("ran %d times, missed %d", len(ran), len(missed))
	}
}

func TestABatchOfTheNewestKeepsOnlyIt(t *testing.T) {
	r := newRecorder()
	ctx := context.Background()
	tree := func(id string) Due {
		d := due("reactor", id, true)
		d.Batch, d.Newest = true, true
		return d
	}
	g := r.gate("t1")
	r.d.Submit(ctx, tree("t1"))
	waitFor(t, func() bool { r.mu.Lock(); defer r.mu.Unlock(); return len(r.started) == 1 })
	for _, id := range []string{"t2", "t3", "t4"} {
		r.d.Submit(ctx, tree(id))
	}
	close(g)
	r.d.Wait()
	if ran, _ := r.got(); !slices.Equal(ran, []string{"t1", "t4"}) {
		t.Fatalf("ran %v", ran)
	}
}

func TestWhatsOnlyForAnIdleHookIsDroppedWhileItRunsAndItsFreeingIsTold(t *testing.T) {
	r := newRecorder()
	freed := make(chan string, 2)
	r.d.Freed = func(hook string) { freed <- hook }
	idle := due("sensor", "t2", true)
	idle.Batch, idle.OnlyIdle = true, true
	g := r.gate("t1")
	r.d.Submit(context.Background(), due("sensor", "t1", true))
	if err := r.d.Awaiting(context.Background(), []Due{idle})(context.Background()); !errors.Is(err, ErrDropped) {
		t.Fatalf("while it ran: %v", err)
	}
	close(g)
	if hook := <-freed; hook != "sensor" || r.d.Busy(hook) {
		t.Fatalf("told that %q is free, busy: %v", hook, r.d.Busy(hook))
	}
	r.d.Submit(context.Background(), idle)
	r.d.Wait()
	if ran, _ := r.got(); !slices.Equal(ran, []string{"t1", "t2"}) {
		t.Fatalf("ran %v", ran)
	}
}

func TestAwaitingARunAndStoppingOne(t *testing.T) {
	r := newRecorder()
	g := r.gate("a")
	r.d.Submit(context.Background(), due("h", "a", true))
	waitFor(t, func() bool { return r.d.Busy("h") })
	batched := due("h", "b", true)
	batched.Batch = true
	awaited := make(chan error, 1)
	go func() { awaited <- r.d.Awaiting(context.Background(), []Due{batched})(context.Background()) }()
	waitFor(t, func() bool { r.d.mu.Lock(); defer r.d.mu.Unlock(); return len(r.d.targets["h"].pending) == 1 })
	close(g)
	if err := <-awaited; err != nil {
		t.Fatalf("awaiting the run that took it: %v", err)
	}

	r.gate("c")
	go r.d.Submit(context.Background(), due("h", "c", true))
	waitFor(t, func() bool { r.mu.Lock(); defer r.mu.Unlock(); return slices.Contains(r.started, "c") })
	if !r.d.Stop(context.Background(), "h", context.Canceled) || r.d.Busy("h") {
		t.Fatal("stopping the run didn't wait for it to end")
	}
	if r.d.Stop(context.Background(), "h", context.Canceled) {
		t.Fatal("stopped a hook with no run")
	}
}

func TestARunThatAsksToBeTriedAgainRunsAgainUnlessADueComesFirst(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var mu sync.Mutex
	var ran []string
	pause := 10 * time.Millisecond
	d := &Dispatcher{Ctx: ctx, Missed: func(Due, time.Duration) {}, Run: func(_ context.Context, due Due) error {
		mu.Lock()
		defer mu.Unlock()
		ran = append(ran, label(due))
		due.Again(pause)
		return nil
	}}
	runs := func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(ran) }
	d.Submit(ctx, due("h", "failed", true))
	waitFor(t, func() bool { return len(runs()) >= 3 })
	mu.Lock()
	pause = time.Hour
	mu.Unlock()
	waitFor(t, func() bool { return slices.Equal(d.Waiting(), []string{"h"}) && !d.Busy("h") })
	before := len(runs())
	d.Submit(ctx, due("h", "changed", true))
	waitFor(t, func() bool { return len(runs()) == before+1 })
	if got := runs(); got[0] != "failed" || got[1] != "failed" || got[before] != "changed" {
		t.Fatalf("ran %v", got)
	}
	waitFor(t, func() bool { return !d.Busy("h") })
	cancel()
	stopped := make(chan struct{})
	go func() { d.Wait(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("stopping didn't end the wait to try again")
	}
	if got := runs(); len(got) != before+1 {
		t.Fatalf("ran again after it stopped: %v", got)
	}
}

func TestClosingTakesWhatIsSubmittedDuringARunAndNothingAfterTheLast(t *testing.T) {
	r := newRecorder()
	last := r.gate("last")
	r.d.Submit(context.Background(), due("h", "last", true))
	waitFor(t, func() bool { return r.d.Busy("h") })
	closed := make(chan struct{})
	go func() { r.d.Close(); close(closed) }()
	waitFor(t, func() bool { r.d.mu.Lock(); defer r.d.mu.Unlock(); return r.d.closing })
	if err := r.d.Awaiting(context.Background(), []Due{due("of the run", "during", true)})(context.Background()); err != nil {
		t.Fatalf("submitted while a run is going: %v", err)
	}
	close(last)
	<-closed
	if err := r.d.Awaiting(context.Background(), []Due{due("h", "after", true)})(context.Background()); !errors.Is(err, ErrDropped) {
		t.Fatalf("submitted once it had closed: %v", err)
	}
	if ran, _ := r.got(); !slices.Equal(ran, []string{"during", "last"}) {
		t.Fatalf("ran %v", ran)
	}
}

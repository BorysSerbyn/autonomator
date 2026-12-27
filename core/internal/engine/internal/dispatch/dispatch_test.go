package dispatch

import (
	"context"
	"errors"
	"slices"
	"strconv"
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
	full    []string
	gates   map[string]chan struct{}
	also    func(id string)
}

func newRecorder() *recorder {
	r := &recorder{gates: map[string]chan struct{}{}, also: func(string) {}}
	r.d = &Dispatcher{
		Hook: func(name string) *Hook { return NewHook(name, wayIn, r.run) },
		Full: func(j Job) {
			r.mu.Lock()
			r.full = append(r.full, label(j))
			r.mu.Unlock()
		},
	}
	return r
}

func (r *recorder) run(ctx context.Context, j Job) error {
	r.mu.Lock()
	g := r.gates[label(j)]
	r.started = append(r.started, label(j))
	r.mu.Unlock()
	if g != nil {
		select {
		case <-g:
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	}
	r.mu.Lock()
	r.ran = append(r.ran, label(j))
	r.mu.Unlock()
	r.also(label(j))
	return nil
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
	return slices.Clone(r.ran), slices.Clone(r.full)
}

func label(j Job) string {
	var ids []string
	for _, e := range j.Why.Observed() {
		ids = append(ids, e.ID)
	}
	return strings.Join(ids, "+")
}

const itsWay = "way"

func wayIn(why occurrence.Actual) Way {
	for _, ev := range why.Observed() {
		return ev.Data[itsWay].(Way)
	}
	return Way{Merges: true}
}

func job(hook, id string, w Way) Job { return jobAt(hook, w, time.Now(), id) }

func jobAt(hook string, w Way, at time.Time, ids ...string) Job {
	var evs []occurrence.Observed
	for i, id := range ids {
		evs = append(evs, occurrence.Observed{ID: id, Type: "t", Stream: "w", At: at.Add(time.Duration(i) * time.Hour), Data: map[string]any{itsWay: w}})
	}
	return Job{Why: occurrence.Of(hook, occurrence.OnEvent, evs...)}
}

var (
	beside = Way{StaleAfter: time.Hour}
	inLine = Way{StaleAfter: time.Hour, OneAtATime: true}
)

func staleAfter(d time.Duration) Way { return Way{StaleAfter: d, OneAtATime: true} }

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
	g := r.gate("a1")
	r.d.Take(job("a", "a1", beside))
	r.d.Take(job("a", "a2", beside))
	r.d.Take(job("a", "a3", beside))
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
	var queued []string
	var qmu sync.Mutex
	r.d.Queued = func(j Job) { qmu.Lock(); queued = append(queued, j.Hook()); qmu.Unlock() }
	g := r.gate("first")
	r.d.Take(job("first", "first", inLine))
	waitFor(t, func() bool { r.mu.Lock(); defer r.mu.Unlock(); return slices.Contains(r.started, "first") })
	loose, tight := job("loose", "loose", staleAfter(2*time.Hour)), job("tight", "tight", staleAfter(time.Minute))
	r.d.Take(loose)
	r.d.Take(tight)
	r.d.Take(job("side", "side", beside))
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
	g := r.gate("first")
	r.d.Take(job("a", "first", beside))
	for i := 0; i < MaxPending+2; i++ {
		r.d.Take(job("a", "more "+strconv.Itoa(i), beside))
	}
	if _, full := r.got(); len(full) != 2 {
		t.Fatalf("%d too many, want 2", len(full))
	}
	if dropped := r.d.Drop("a"); len(dropped) != MaxPending || label(dropped[0]) != "more 0" {
		t.Fatalf("dropped %d, want the %d waiting behind the running one", len(dropped), MaxPending)
	}
	close(g)
	r.d.Wait()
	if ran, _ := r.got(); !slices.Equal(ran, []string{"first"}) {
		t.Fatalf("what waited still ran after Drop: %v", ran)
	}

	r2 := newRecorder()
	g2 := r2.gate("x")
	r2.d.Take(job("x", "x", inLine))
	waitFor(t, func() bool { r2.mu.Lock(); defer r2.mu.Unlock(); return slices.Contains(r2.started, "x") })
	r2.d.Take(job("y", "y", inLine))
	if d := r2.d.Drop("y"); len(d) != 1 || label(d[0]) != "y" || d[0].QueuedAt == nil {
		t.Fatalf("dropped %+v", d)
	}
	close(g2)
	r2.d.Wait()
	if ran, _ := r2.got(); !slices.Equal(ran, []string{"x"}) {
		t.Fatalf("ran %v", ran)
	}
}

func TestWaitingListsOnlyWhatHasAJobNotRunYet(t *testing.T) {
	r := newRecorder()
	g := r.gate("first")
	r.d.Take(job("a", "first", inLine))
	waitFor(t, func() bool { r.mu.Lock(); defer r.mu.Unlock(); return slices.Contains(r.started, "first") })
	if w := r.d.Waiting(); len(w) != 0 {
		t.Fatalf("a run already going is waiting: %v", w)
	}
	r.d.Take(job("a", "more", beside))
	r.d.Take(job("b", "b", inLine))
	if w := r.d.Waiting(); !slices.Equal(w, []string{"a", "b"}) {
		t.Fatalf("waiting %v, want [a b]", w)
	}
	close(g)
	r.d.Wait()
	if w := r.d.Waiting(); len(w) != 0 {
		t.Fatalf("still waiting once all ran: %v", w)
	}
}

func TestWhatsTakenTogetherIsOrderedToo(t *testing.T) {
	r := newRecorder()
	var queued []string
	var qmu sync.Mutex
	r.d.Queued = func(j Job) { qmu.Lock(); queued = append(queued, j.Hook()); qmu.Unlock() }
	g := r.gate("tight")
	loose, tight := job("loose", "loose", staleAfter(2*time.Hour)), job("tight", "tight", staleAfter(time.Minute))
	r.d.Take(tight, job("mid", "mid", inLine), loose)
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
	g := r.gate("first")
	r.d.Take(job("first", "first", inLine))
	waitFor(t, func() bool { r.mu.Lock(); defer r.mu.Unlock(); return slices.Contains(r.started, "first") })
	r.d.Take(jobAt("routine", inLine, time.Now().Add(-55*time.Minute), "routine"))
	r.d.Take(job("hook", "hook", staleAfter(10*time.Minute)))
	close(g)
	r.d.Wait()
	if ran, _ := r.got(); !slices.Equal(ran, []string{"first", "routine", "hook"}) {
		t.Fatalf("ran %v", ran)
	}
}

func TestAnEventDatedAheadDoesntWaitBehindEverything(t *testing.T) {
	r := newRecorder()
	g := r.gate("first")
	r.d.Take(job("first", "first", inLine))
	waitFor(t, func() bool { r.mu.Lock(); defer r.mu.Unlock(); return slices.Contains(r.started, "first") })
	r.d.Take(jobAt("routine", inLine, time.Now().Add(-45*time.Minute), "routine"))
	r.d.Take(jobAt("hook", staleAfter(10*time.Minute), time.Now().Add(time.Hour), "ahead", "later"))
	close(g)
	r.d.Wait()
	if ran, _ := r.got(); !slices.Equal(ran, []string{"first", "ahead+later", "routine"}) {
		t.Fatalf("ran %v", ran)
	}
}

func TestAskingABusyHookTwiceMoreRunsItOnceMore(t *testing.T) {
	r := newRecorder()
	asked := func() Job { return Job{Why: occurrence.Of("g", occurrence.Manual)} }
	g := r.gate("")
	r.d.Take(asked())
	waitFor(t, func() bool { r.mu.Lock(); defer r.mu.Unlock(); return len(r.started) == 1 })
	r.d.Take(asked())
	r.d.Take(asked())
	r.mu.Lock()
	delete(r.gates, "")
	r.mu.Unlock()
	close(g)
	r.d.Wait()
	if ran, full := r.got(); len(ran) != 2 || len(full) != 0 {
		t.Fatalf("ran %d times, %d too many", len(ran), len(full))
	}
}

func TestABatchOfTheNewestKeepsOnlyIt(t *testing.T) {
	r := newRecorder()
	tree := func(id string) Job { return job("reactor", id, Way{Merges: true, Keeps: 1}) }
	g := r.gate("t1")
	r.d.Take(tree("t1"))
	waitFor(t, func() bool { r.mu.Lock(); defer r.mu.Unlock(); return len(r.started) == 1 })
	for _, id := range []string{"t2", "t3", "t4"} {
		r.d.Take(tree(id))
	}
	close(g)
	r.d.Wait()
	if ran, _ := r.got(); !slices.Equal(ran, []string{"t1", "t4"}) {
		t.Fatalf("ran %v", ran)
	}
}

func TestWhatsOnlyForAnIdleHookIsDroppedWhileItRuns(t *testing.T) {
	r := newRecorder()
	idle := job("sensor", "t2", Way{Merges: true, OnlyIdle: true})
	g := r.gate("t1")
	r.d.Take(job("sensor", "t1", beside))
	if err := r.d.Awaiting(idle)(context.Background()); !errors.Is(err, ErrDropped) {
		t.Fatalf("while it ran: %v", err)
	}
	close(g)
	r.d.Wait()
	r.d.Take(idle)
	r.d.Wait()
	if ran, _ := r.got(); !slices.Equal(ran, []string{"t1", "t2"}) {
		t.Fatalf("ran %v", ran)
	}
}

func TestTheSameEventHandedOverAgainIsOneJobAndWhoeverAwaitsItIsAnswered(t *testing.T) {
	r := newRecorder()
	g := r.gate("a")
	r.d.Take(job("h", "a", beside), job("h", "b", beside))
	waitFor(t, func() bool { r.mu.Lock(); defer r.mu.Unlock(); return slices.Contains(r.started, "a") })
	running, waiting := r.d.Awaiting(job("h", "a", beside)), r.d.Awaiting(job("h", "b", beside))
	close(g)
	if err := errors.Join(running(context.Background()), waiting(context.Background())); err != nil {
		t.Fatal(err)
	}
	r.d.Wait()
	if ran, _ := r.got(); !slices.Equal(ran, []string{"a", "b"}) {
		t.Fatalf("ran %v", ran)
	}
}

func TestCatchingUpComesAfterEverythingElseAndNeverCountsAsTooMany(t *testing.T) {
	r := newRecorder()
	g := r.gate("first")
	r.d.Take(job("h", "first", beside))
	want := []string{"first"}
	catchUp := func(id string) Job {
		return Job{Why: occurrence.Of("h", occurrence.CatchUp, job("h", id, Way{}).Why.Observed()...)}
	}
	for i := range MaxPending + 1 {
		r.d.Take(catchUp("gap " + strconv.Itoa(i)))
	}
	for i := range MaxPending + 1 {
		r.d.Take(job("h", strconv.Itoa(i), beside))
		want = append(want, strconv.Itoa(i))
	}
	for i := range MaxPending + 1 {
		want = append(want, "gap "+strconv.Itoa(i))
	}
	close(g)
	r.d.Wait()
	last := strconv.Itoa(MaxPending)
	want = slices.DeleteFunc(want, func(id string) bool { return id == last })
	if ran, full := r.got(); !slices.Equal(ran, want) || !slices.Equal(full, []string{last}) {
		t.Fatalf("ran %v, too many %v", ran, full)
	}
}

func TestAwaitingARunAndStoppingOne(t *testing.T) {
	r := newRecorder()
	g := r.gate("a")
	r.d.Take(job("h", "a", beside))
	waitFor(t, func() bool { return r.d.Busy("h") })
	awaited := make(chan error, 1)
	go func() { awaited <- r.d.Awaiting(job("h", "b", Way{Merges: true}))(context.Background()) }()
	waitFor(t, func() bool { r.d.mu.Lock(); defer r.d.mu.Unlock(); return len(r.d.targets["h"].pending) == 1 })
	close(g)
	if err := <-awaited; err != nil {
		t.Fatalf("awaiting the run that took it: %v", err)
	}

	r.gate("c")
	go r.d.Take(job("h", "c", beside))
	waitFor(t, func() bool { r.mu.Lock(); defer r.mu.Unlock(); return slices.Contains(r.started, "c") })
	if !r.d.Stop(context.Background(), "h", context.Canceled) || r.d.Busy("h") {
		t.Fatal("stopping the run didn't wait for it to end")
	}
	if r.d.Stop(context.Background(), "h", context.Canceled) {
		t.Fatal("stopped a hook with no run")
	}
}

func TestARunThatAsksToBeTriedAgainRunsAgainUnlessAJobComesFirst(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var mu sync.Mutex
	var ran []string
	pause := 10 * time.Millisecond
	d := &Dispatcher{Hook: func(name string) *Hook {
		return NewHook(name, wayIn, func(_ context.Context, j Job) error {
			mu.Lock()
			defer mu.Unlock()
			ran = append(ran, label(j))
			j.Again(pause)
			return nil
		})
	}}
	d.RunsUnder(ctx)
	runs := func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(ran) }
	d.Take(job("h", "failed", beside))
	waitFor(t, func() bool { return len(runs()) >= 3 })
	mu.Lock()
	pause = time.Hour
	mu.Unlock()
	waitFor(t, func() bool { return slices.Equal(d.Waiting(), []string{"h"}) && !d.Busy("h") })
	before := len(runs())
	d.Take(job("h", "changed", beside))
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
	r.d.Take(job("h", "last", beside))
	waitFor(t, func() bool { return r.d.Busy("h") })
	closed := make(chan struct{})
	go func() { r.d.Close(); close(closed) }()
	waitFor(t, func() bool { r.d.mu.Lock(); defer r.d.mu.Unlock(); return r.d.closing })
	if err := r.d.Awaiting(job("of the run", "during", beside))(context.Background()); err != nil {
		t.Fatalf("submitted while a run is going: %v", err)
	}
	close(last)
	<-closed
	if err := r.d.Awaiting(job("h", "after", beside))(context.Background()); !errors.Is(err, ErrDropped) {
		t.Fatalf("submitted once it had closed: %v", err)
	}
	if ran, _ := r.got(); !slices.Equal(ran, []string{"during", "last"}) {
		t.Fatalf("ran %v", ran)
	}
}

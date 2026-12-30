package dispatch

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/going"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type recorder struct {
	d       *Dispatcher
	mu      sync.Mutex
	ran     []string
	started []string
	full    []string
	gates   map[string]chan struct{}
	admits  func(j Job) (occurrence.Actual, bool)
	queued  func(j Job)
}

type atTheDoor struct{ r *recorder }

func (a atTheDoor) Admits(_ context.Context, j Job) (occurrence.Actual, bool) { return a.r.admits(j) }
func (a atTheDoor) Queued(j Job)                                              { a.r.queued(j) }
func (a atTheDoor) Full(j Job) {
	a.r.mu.Lock()
	defer a.r.mu.Unlock()
	a.r.full = append(a.r.full, label(j))
}

func newRecorder() *recorder {
	r := &recorder{gates: map[string]chan struct{}{}, queued: func(Job) {}, admits: func(j Job) (occurrence.Actual, bool) { return j.Why, true }}
	r.d = &Dispatcher{Going: &going.Count{}}
	return r
}

func (r *recorder) takes(jobs ...Job) {
	for _, j := range jobs {
		j.Admits = atTheDoor{r}
		_ = r.d.Take(context.Background(), *j.InTurn(r.run))
	}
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
			return ctx.Err()
		}
	}
	r.mu.Lock()
	r.ran = append(r.ran, label(j))
	r.mu.Unlock()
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

func job(hook, id string, w Way) Job { return jobAt(hook, w, time.Now(), id) }

func jobAt(hook string, w Way, at time.Time, ids ...string) Job {
	var evs []occurrence.Observed
	for i, id := range ids {
		evs = append(evs, occurrence.Observed{ID: id, Type: "t", Stream: "w", At: at.Add(time.Duration(i) * time.Hour)})
	}
	return Job{Why: occurrence.Of(hook, occurrence.OnEvent, evs...), Way: w}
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
	r.takes(job("a", "a1", beside))
	r.takes(job("a", "a2", beside))
	r.takes(job("a", "a3", beside))
	if !r.d.Busy("a") {
		t.Fatal("a isn't busy while it runs")
	}
	if ran, _ := r.got(); len(ran) != 0 {
		t.Fatalf("ran before the first finished: %v", ran)
	}
	close(g)
	waitFor(t, func() bool { ran, _ := r.got(); return len(ran) == 3 })
	r.d.Going.Wait()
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
	r.queued = func(j Job) { qmu.Lock(); queued = append(queued, j.Of()); qmu.Unlock() }
	g := r.gate("first")
	r.takes(job("first", "first", inLine))
	waitFor(t, func() bool { r.mu.Lock(); defer r.mu.Unlock(); return slices.Contains(r.started, "first") })
	loose, tight := job("loose", "loose", staleAfter(2*time.Hour)), job("tight", "tight", staleAfter(time.Minute))
	r.takes(loose)
	r.takes(tight)
	r.takes(job("side", "side", beside))
	waitFor(t, func() bool { ran, _ := r.got(); return slices.Contains(ran, "side") })
	if ran, _ := r.got(); slices.Contains(ran, "tight") || slices.Contains(ran, "loose") {
		t.Fatalf("queued runs didn't wait their turn: %v", ran)
	}
	close(g)
	r.d.Going.Wait()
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
	r.takes(job("a", "first", beside))
	for i := 0; i < MaxPending+2; i++ {
		r.takes(job("a", "more "+strconv.Itoa(i), beside))
	}
	if _, full := r.got(); len(full) != 2 {
		t.Fatalf("%d too many, want 2", len(full))
	}
	if dropped := r.d.Drop("a"); len(dropped) != MaxPending || label(dropped[0]) != "more 0" {
		t.Fatalf("dropped %d, want the %d waiting behind the running one", len(dropped), MaxPending)
	}
	close(g)
	r.d.Going.Wait()
	if ran, _ := r.got(); !slices.Equal(ran, []string{"first"}) {
		t.Fatalf("what waited still ran after Drop: %v", ran)
	}

	r2 := newRecorder()
	g2 := r2.gate("x")
	r2.takes(job("x", "x", inLine))
	waitFor(t, func() bool { r2.mu.Lock(); defer r2.mu.Unlock(); return slices.Contains(r2.started, "x") })
	r2.takes(job("y", "y", inLine))
	if d := r2.d.Drop("y"); len(d) != 1 || label(d[0]) != "y" || d[0].QueuedAt == nil {
		t.Fatalf("dropped %+v", d)
	}
	close(g2)
	r2.d.Going.Wait()
	if ran, _ := r2.got(); !slices.Equal(ran, []string{"x"}) {
		t.Fatalf("ran %v", ran)
	}
}

func TestWhatsTakenTogetherIsOrderedToo(t *testing.T) {
	r := newRecorder()
	var queued []string
	var qmu sync.Mutex
	r.queued = func(j Job) { qmu.Lock(); queued = append(queued, j.Of()); qmu.Unlock() }
	g := r.gate("tight")
	loose, tight := job("loose", "loose", staleAfter(2*time.Hour)), job("tight", "tight", staleAfter(time.Minute))
	r.takes(tight, job("mid", "mid", inLine), loose)
	qmu.Lock()
	got := slices.Clone(queued)
	qmu.Unlock()
	if !slices.Equal(got, []string{"mid", "loose"}) {
		t.Fatalf("queued %v", got)
	}
	close(g)
	r.d.Going.Wait()
	if ran, _ := r.got(); !slices.Equal(ran, []string{"tight", "mid", "loose"}) {
		t.Fatalf("ran %v", ran)
	}
}

func TestWhatGoesStaleSoonestGoesFirst(t *testing.T) {
	r := newRecorder()
	g := r.gate("first")
	r.takes(job("first", "first", inLine))
	waitFor(t, func() bool { r.mu.Lock(); defer r.mu.Unlock(); return slices.Contains(r.started, "first") })
	r.takes(jobAt("routine", inLine, time.Now().Add(-55*time.Minute), "routine"))
	r.takes(job("hook", "hook", staleAfter(10*time.Minute)))
	close(g)
	r.d.Going.Wait()
	if ran, _ := r.got(); !slices.Equal(ran, []string{"first", "routine", "hook"}) {
		t.Fatalf("ran %v", ran)
	}
}

func TestAnEventDatedAheadDoesntWaitBehindEverything(t *testing.T) {
	r := newRecorder()
	g := r.gate("first")
	r.takes(job("first", "first", inLine))
	waitFor(t, func() bool { r.mu.Lock(); defer r.mu.Unlock(); return slices.Contains(r.started, "first") })
	r.takes(jobAt("routine", inLine, time.Now().Add(-45*time.Minute), "routine"))
	r.takes(jobAt("hook", staleAfter(10*time.Minute), time.Now().Add(time.Hour), "ahead", "later"))
	close(g)
	r.d.Going.Wait()
	if ran, _ := r.got(); !slices.Equal(ran, []string{"first", "ahead+later", "routine"}) {
		t.Fatalf("ran %v", ran)
	}
}

func TestWhatsDueWaitsOnceForTheLatestAndACatchUpComesAfterARunByHand(t *testing.T) {
	r := newRecorder()
	g := r.gate("first")
	r.takes(job("h", "first", beside))
	due := Way{StaleAfter: time.Hour, OnlyLatest: true}
	for i := range MaxPending + 1 {
		r.takes(job("h", "due "+strconv.Itoa(i), due))
	}
	catchUp := job("h", "gap", Way{OnlyLatest: true})
	catchUp.Why = occurrence.Of("h", occurrence.CatchUp, catchUp.Why.Observed()...)
	r.takes(catchUp)
	r.takes(job("h", "by hand", beside))
	close(g)
	r.d.Going.Wait()
	if ran, full := r.got(); !slices.Equal(ran, []string{"first", "by hand", "gap"}) || len(full) != 0 {
		t.Fatalf("ran %v, too many %v", ran, full)
	}
}

func TestStoppingARunWaitsForItToEnd(t *testing.T) {
	r := newRecorder()
	r.gate("c")
	r.takes(job("h", "c", beside))
	waitFor(t, func() bool { r.mu.Lock(); defer r.mu.Unlock(); return slices.Contains(r.started, "c") })
	if !r.d.Stop(context.Background(), "h", context.Canceled) || r.d.Busy("h") {
		t.Fatal("stopping the run didn't wait for it to end")
	}
	if r.d.Stop(context.Background(), "h", context.Canceled) {
		t.Fatal("stopped an automation with no run")
	}
}

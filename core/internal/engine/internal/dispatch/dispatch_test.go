package dispatch

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/going"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type recorder struct {
	d       *Dispatcher
	mu      sync.Mutex
	ran     []string
	started []string
	dropped []string
	queued  []string
	gates   map[string]chan struct{}
	does    func(ctx context.Context, w *work)
}

type work struct {
	r         *recorder
	of, label string
	left      func(ctx context.Context)
	isTaken   *atomic.Bool
	isRed     *atomic.Bool
}

func (w *work) Does(ctx context.Context) Went {
	w.r.does(ctx, w)
	return Went{Left: w.left, StillWaits: !w.MayBegin()}
}
func (w *work) MayBegin() bool { return w.isRed == nil || !w.isRed.Load() }
func (w *work) IsFor(why occurrence.Actual) {
	var ids []string
	for _, ev := range why.Observed() {
		ids = append(ids, ev.ID)
	}
	w.label = strings.Join(ids, "+")
}
func (w *work) HeldUp() Work               { return w }
func (w *work) NothingLeft() bool          { return w.isTaken != nil && w.isTaken.Load() }
func (w *work) Queued(time.Time)           { w.r.notes(&w.r.queued, w.of) }
func (w *work) Dropped(state.Write, error) { w.r.notes(&w.r.dropped, w.label) }

func newRecorder() *recorder {
	r := &recorder{gates: map[string]chan struct{}{}}
	var oneAtATime sync.Mutex
	r.d = &Dispatcher{Going: &going.Count{}, Tells: func(...string) {}, Applies: func(_ context.Context, change func() Change) {
		oneAtATime.Lock()
		defer oneAtATime.Unlock()
		is := change()
		if is.Waits != nil {
			is.Waits.Queued(is.Since)
		}
		for _, w := range is.Dropped {
			w.Dropped(state.Write{}, is.Why)
		}
	}}
	r.does = r.run
	return r
}

func (r *recorder) notes(in *[]string, what string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	*in = append(*in, what)
}

func (r *recorder) takes(jobs ...Job) {
	for _, j := range jobs {
		j.Work.(*work).r = r
		_ = r.d.Take(context.Background(), j)
	}
}

func (r *recorder) run(ctx context.Context, w *work) {
	r.mu.Lock()
	g := r.gates[w.label]
	r.started = append(r.started, w.label)
	r.mu.Unlock()
	if g != nil {
		select {
		case <-g:
		case <-ctx.Done():
			return
		}
	}
	r.notes(&r.ran, w.label)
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
	return slices.Clone(r.ran), slices.Clone(r.dropped)
}

func job(hook, id string, w Way) Job { return jobAt(hook, w, time.Now(), id) }

func jobAt(hook string, w Way, at time.Time, ids ...string) Job {
	var evs []occurrence.Observed
	for i, id := range ids {
		evs = append(evs, occurrence.Observed{ID: id, Type: "t", Stream: "w", At: at.Add(time.Duration(i) * time.Hour)})
	}
	return Job{Why: occurrence.Of(hook, occurrence.OnEvent, evs...), Way: w, Work: &work{of: hook, label: strings.Join(ids, "+")}}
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
	if !slices.Equal(r.queued, []string{"loose", "tight"}) {
		t.Fatalf("queued %v", r.queued)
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
	dropped := r.d.Drop(context.Background(), "a", context.Canceled)
	if _, all := r.got(); dropped != MaxPending || all[2] != "more 0" {
		t.Fatalf("dropped %d, want the %d waiting behind the running one", dropped, MaxPending)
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
	if d := r2.d.Drop(context.Background(), "y", context.Canceled); d != 1 || !slices.Equal(r2.queued, []string{"y"}) {
		t.Fatalf("dropped %d, and queued %v", d, r2.queued)
	}
	close(g2)
	r2.d.Going.Wait()
	if ran, _ := r2.got(); !slices.Equal(ran, []string{"x"}) {
		t.Fatalf("ran %v", ran)
	}
}

func TestWhatsTakenTogetherIsOrderedToo(t *testing.T) {
	r := newRecorder()
	g := r.gate("tight")
	loose, tight := job("loose", "loose", staleAfter(2*time.Hour)), job("tight", "tight", staleAfter(time.Minute))
	r.takes(tight, job("mid", "mid", inLine), loose)
	if !slices.Equal(r.queued, []string{"mid", "loose"}) {
		t.Fatalf("queued %v", r.queued)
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
	catchUp := job("h", "gap", Way{})
	catchUp.Why = occurrence.Of("h", occurrence.CatchUp, catchUp.Why.Observed()...)
	r.takes(catchUp)
	r.takes(job("h", "by hand", beside))
	close(g)
	r.d.Going.Wait()
	if ran, gaveWay := r.got(); !slices.Equal(ran, []string{"first", "due " + strconv.Itoa(MaxPending), "by hand", "gap"}) || len(gaveWay) != MaxPending || gaveWay[0] != "due 0" {
		t.Fatalf("ran %v, and %v gave way", ran, gaveWay)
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

func TestAJobAskedForAgainAsItEndsGetsAnotherTurn(t *testing.T) {
	r, turns := newRecorder(), 0
	r.does = func(context.Context, *work) {
		if turns++; turns == 1 {
			r.takes(job("brief", "b2", beside))
		}
	}
	r.takes(job("brief", "b1", beside))
	r.d.Going.Wait()
	if turns != 2 {
		t.Fatalf("%d turns", turns)
	}
}

func TestWhatARunLeavesToDoHoldsUpItsOwnTargetButNotTheOthers(t *testing.T) {
	r, over := newRecorder(), make(chan struct{})
	first := job("h", "first", inLine)
	first.Work.(*work).left = func(context.Context) { <-over }
	r.takes(first, job("h", "again", inLine), job("other", "other", inLine))
	waitFor(t, func() bool { ran, _ := r.got(); return slices.Equal(ran, []string{"first", "other"}) })
	if r.d.Stop(context.Background(), "h", context.Canceled) || !r.d.Busy("h") {
		t.Fatal("a run that's over was stopped, or its target let go of")
	}
	close(over)
	r.d.Going.Wait()
	if ran, _ := r.got(); !slices.Equal(ran, []string{"first", "other", "again"}) {
		t.Fatalf("ran %v", ran)
	}
}

func TestWhoHearsTheJobsOfATargetIsToldWhenOneIsOverOrDropped(t *testing.T) {
	r := newRecorder()
	var told []string
	r.d.Tells = func(of ...string) { told = append(told, of...) }
	first := r.gate("first")
	r.takes(job("sheet", "first", beside), job("sheet", "second", beside))
	r.d.Drop(context.Background(), "sheet", context.Canceled)
	close(first)
	r.d.Going.Wait()
	if !slices.Equal(told, []string{"sheet", "sheet"}) {
		t.Fatalf("told of %q", told)
	}
}

func TestAJobWhoseAllIsTakenNeverBegins(t *testing.T) {
	r, taken := newRecorder(), &atomic.Bool{}
	takenAlong := func(label string) Job {
		j := job("h", label, beside)
		j.Work.(*work).isTaken = taken
		return j
	}
	first := r.gate("first")
	r.takes(job("h", "first", beside), takenAlong("waits as it's taken"), job("h", "last", beside))
	taken.Store(true)
	r.takes(takenAlong("comes once it's taken"))
	close(first)
	r.d.Going.Wait()
	r.takes(takenAlong("comes as none goes"))
	r.d.Going.Wait()
	if ran, _ := r.got(); !slices.Equal(ran, []string{"first", "last"}) || r.d.Busy("h") {
		t.Fatalf("ran %v", ran)
	}
}

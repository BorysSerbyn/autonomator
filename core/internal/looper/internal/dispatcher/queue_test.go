package dispatcher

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

	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/going"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/state"
)

type parcel struct {
	label string
	at    time.Time
}

type parcels []parcel

func (ps parcels) Empty() bool { return len(ps) == 0 }

func (ps parcels) Earliest() (at time.Time) {
	for _, p := range ps {
		if at.IsZero() || p.at.Before(at) {
			at = p.at
		}
	}
	return at
}

func (ps parcels) Without(others parcels) parcels {
	return slices.DeleteFunc(slices.Clone(ps), func(p parcel) bool {
		return slices.ContainsFunc(others, func(o parcel) bool { return o.label == p.label })
	})
}

func (ps parcels) And(later parcels) parcels { return slices.Concat(ps, later) }

func (ps parcels) Latest(most int) (latest, older parcels) {
	at := max(0, len(ps)-most)
	return ps[at:], ps[:at]
}

func (ps parcels) String() string {
	var labels []string
	for _, p := range ps {
		labels = append(labels, p.label)
	}
	return strings.Join(labels, "+")
}

const (
	mostPending = 5
	mostHeldUp  = 20
)

type recorder struct {
	q       *Queue[parcels, string]
	told    []string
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
	tries     func(starts Starts)
	isTaken   *atomic.Bool
	isRed     *atomic.Bool
}

func (w *work) Does(ctx context.Context, starts Starts) Left {
	if w.tries != nil {
		w.tries(starts)
	} else if w.MayBegin() {
		_ = starts(func(state.Write) error { return nil })
	}
	w.r.does(ctx, w)
	return Left{ToDo: w.left, StillWaits: !w.MayBegin()}
}
func (w *work) MayBegin() bool                { return w.isRed == nil || !w.isRed.Load() }
func (w *work) IsFor(why parcels)             { w.label = why.String() }
func (w *work) HeldUp() Work[parcels]         { return w }
func (w *work) NothingLeft() bool             { return w.isTaken != nil && w.isTaken.Load() }
func (w *work) Queued(state.Write, time.Time) { w.r.notes(&w.r.queued, w.of) }
func (w *work) Dropped(state.Write, error)    { w.r.notes(&w.r.dropped, w.label) }

func newRecorder() *recorder {
	r := &recorder{gates: map[string]chan struct{}{}}
	var oneAtATime sync.Mutex
	r.q = NewQueue[parcels, string](&Dispatcher{Going: &going.Count{}, Under: context.Background, Moved: func(jobsOf ...string) { r.told = append(r.told, jobsOf...) },
		Write: func(_ context.Context, write func(w state.Write) error) error {
			oneAtATime.Lock()
			defer oneAtATime.Unlock()
			return write(state.Write{})
		}}, Most{Pending: mostPending, HeldUp: mostHeldUp}, WhyDropped{})
	r.does = r.run
	return r
}

func (r *recorder) notes(in *[]string, what string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	*in = append(*in, what)
}

func (r *recorder) takes(jobs ...given) {
	for _, j := range jobs {
		j.work.r = r
		_ = r.q.dispatcher.Takes(context.Background(), r.q.Job(j.work.of, j.why, j.way, j.work))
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

type given struct {
	why  parcels
	way  Way
	work *work
}

func jobOf(of, label string, w Way) given { return jobAt(of, w, time.Now(), label) }

func jobAt(of string, w Way, at time.Time, labels ...string) given {
	var why parcels
	for i, label := range labels {
		why = append(why, parcel{label: label, at: at.Add(time.Duration(i) * time.Hour)})
	}
	return given{why: why, way: w, work: &work{of: of, label: why.String()}}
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

func TestOneJobOfAThingAtATimeInOrder(t *testing.T) {
	r := newRecorder()
	g := r.gate("a1")
	r.takes(jobOf("a", "a1", beside))
	r.takes(jobOf("a", "a2", beside))
	r.takes(jobOf("a", "a3", beside))
	if !r.q.Busy("a") {
		t.Fatal("a isn't busy while it runs")
	}
	if ran, _ := r.got(); len(ran) != 0 {
		t.Fatalf("ran before the first finished: %v", ran)
	}
	close(g)
	waitFor(t, func() bool { ran, _ := r.got(); return len(ran) == 3 })
	r.q.dispatcher.Going.Wait()
	if ran, _ := r.got(); !slices.Equal(ran, []string{"a1", "a2", "a3"}) {
		t.Fatalf("ran %v", ran)
	}
	if r.q.Busy("a") {
		t.Fatal("a is still busy")
	}
}

func TestQueueAndParallel(t *testing.T) {
	r := newRecorder()
	g := r.gate("first")
	r.takes(jobOf("first", "first", inLine))
	waitFor(t, func() bool { r.mu.Lock(); defer r.mu.Unlock(); return slices.Contains(r.started, "first") })
	loose, tight := jobOf("loose", "loose", staleAfter(2*time.Hour)), jobOf("tight", "tight", staleAfter(time.Minute))
	r.takes(loose)
	r.takes(tight)
	r.takes(jobOf("side", "side", beside))
	waitFor(t, func() bool { ran, _ := r.got(); return slices.Contains(ran, "side") })
	if ran, _ := r.got(); slices.Contains(ran, "tight") || slices.Contains(ran, "loose") {
		t.Fatalf("queued runs didn't wait their turn: %v", ran)
	}
	close(g)
	r.q.dispatcher.Going.Wait()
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
	r.takes(jobOf("a", "first", beside))
	for i := 0; i < mostPending+2; i++ {
		r.takes(jobOf("a", "more "+strconv.Itoa(i), beside))
	}
	if _, full := r.got(); len(full) != 2 {
		t.Fatalf("%d too many, want 2", len(full))
	}
	dropped := r.q.Drop(context.Background(), "a", context.Canceled)
	if _, all := r.got(); dropped != mostPending || all[2] != "more 0" {
		t.Fatalf("dropped %d, want the %d waiting behind the running one", dropped, mostPending)
	}
	close(g)
	r.q.dispatcher.Going.Wait()
	if ran, _ := r.got(); !slices.Equal(ran, []string{"first"}) {
		t.Fatalf("what waited still ran after Drop: %v", ran)
	}

	r2 := newRecorder()
	g2 := r2.gate("x")
	r2.takes(jobOf("x", "x", inLine))
	waitFor(t, func() bool { r2.mu.Lock(); defer r2.mu.Unlock(); return slices.Contains(r2.started, "x") })
	r2.takes(jobOf("y", "y", inLine))
	if d := r2.q.Drop(context.Background(), "y", context.Canceled); d != 1 || !slices.Equal(r2.queued, []string{"y"}) {
		t.Fatalf("dropped %d, and queued %v", d, r2.queued)
	}
	close(g2)
	r2.q.dispatcher.Going.Wait()
	if ran, _ := r2.got(); !slices.Equal(ran, []string{"x"}) {
		t.Fatalf("ran %v", ran)
	}
}

func TestWhatsTakenTogetherIsOrderedToo(t *testing.T) {
	r := newRecorder()
	g := r.gate("tight")
	loose, tight := jobOf("loose", "loose", staleAfter(2*time.Hour)), jobOf("tight", "tight", staleAfter(time.Minute))
	r.takes(tight, jobOf("mid", "mid", inLine), loose)
	if !slices.Equal(r.queued, []string{"mid", "loose"}) {
		t.Fatalf("queued %v", r.queued)
	}
	close(g)
	r.q.dispatcher.Going.Wait()
	if ran, _ := r.got(); !slices.Equal(ran, []string{"tight", "mid", "loose"}) {
		t.Fatalf("ran %v", ran)
	}
}

func TestWhatGoesStaleSoonestGoesFirst(t *testing.T) {
	r := newRecorder()
	g := r.gate("first")
	r.takes(jobOf("first", "first", inLine))
	waitFor(t, func() bool { r.mu.Lock(); defer r.mu.Unlock(); return slices.Contains(r.started, "first") })
	r.takes(jobAt("routine", inLine, time.Now().Add(-55*time.Minute), "routine"))
	r.takes(jobOf("hook", "hook", staleAfter(10*time.Minute)))
	close(g)
	r.q.dispatcher.Going.Wait()
	if ran, _ := r.got(); !slices.Equal(ran, []string{"first", "routine", "hook"}) {
		t.Fatalf("ran %v", ran)
	}
}

func TestAnEventDatedAheadDoesntWaitBehindEverything(t *testing.T) {
	r := newRecorder()
	g := r.gate("first")
	r.takes(jobOf("first", "first", inLine))
	waitFor(t, func() bool { r.mu.Lock(); defer r.mu.Unlock(); return slices.Contains(r.started, "first") })
	r.takes(jobAt("routine", inLine, time.Now().Add(-45*time.Minute), "routine"))
	r.takes(jobAt("hook", staleAfter(10*time.Minute), time.Now().Add(time.Hour), "ahead", "later"))
	close(g)
	r.q.dispatcher.Going.Wait()
	if ran, _ := r.got(); !slices.Equal(ran, []string{"first", "ahead+later", "routine"}) {
		t.Fatalf("ran %v", ran)
	}
}

func TestTheLatestTakesThePlaceOfWhatWaitsAndWhatGoesAfterOthersIsLast(t *testing.T) {
	r := newRecorder()
	g := r.gate("first")
	r.takes(jobOf("h", "first", beside))
	due := Way{StaleAfter: time.Hour, OnlyLatest: true}
	for i := range mostPending + 1 {
		r.takes(jobOf("h", "due "+strconv.Itoa(i), due))
	}
	r.takes(jobOf("h", "last of all", Way{AfterOthers: true}))
	r.takes(jobOf("h", "by hand", beside))
	close(g)
	r.q.dispatcher.Going.Wait()
	if ran, gaveWay := r.got(); !slices.Equal(ran, []string{"first", "due " + strconv.Itoa(mostPending), "by hand", "last of all"}) || len(gaveWay) != mostPending || gaveWay[0] != "due 0" {
		t.Fatalf("ran %v, and %v gave way", ran, gaveWay)
	}
}

func TestStoppingAJobWaitsForItToEnd(t *testing.T) {
	r := newRecorder()
	r.gate("c")
	r.takes(jobOf("h", "c", beside))
	waitFor(t, func() bool { r.mu.Lock(); defer r.mu.Unlock(); return slices.Contains(r.started, "c") })
	if !r.q.Stop(context.Background(), "h", context.Canceled) || r.q.Busy("h") {
		t.Fatal("stopping the run didn't wait for it to end")
	}
	if r.q.Stop(context.Background(), "h", context.Canceled) {
		t.Fatal("stopped an automation with no run")
	}
}

func TestAJobAskedForAgainAsItEndsGetsAnotherTurn(t *testing.T) {
	r, turns := newRecorder(), 0
	r.does = func(context.Context, *work) {
		if turns++; turns == 1 {
			r.takes(jobOf("brief", "b2", beside))
		}
	}
	r.takes(jobOf("brief", "b1", beside))
	r.q.dispatcher.Going.Wait()
	if turns != 2 {
		t.Fatalf("%d turns", turns)
	}
}

func TestWhatAJobLeavesToDoHoldsUpItsOwnThingButNotTheOthers(t *testing.T) {
	r, over := newRecorder(), make(chan struct{})
	first := jobOf("h", "first", inLine)
	first.work.left = func(context.Context) { <-over }
	r.takes(first, jobOf("h", "again", inLine), jobOf("other", "other", inLine))
	waitFor(t, func() bool { ran, _ := r.got(); return slices.Equal(ran, []string{"first", "other"}) })
	if r.q.Stop(context.Background(), "h", context.Canceled) || !r.q.Busy("h") {
		t.Fatal("a run that's over was stopped, or its target let go of")
	}
	close(over)
	r.q.dispatcher.Going.Wait()
	if ran, _ := r.got(); !slices.Equal(ran, []string{"first", "other", "again"}) {
		t.Fatalf("ran %v", ran)
	}
}

func TestWhoHearsTheJobsOfAThingIsToldWhenOneIsOverOrDropped(t *testing.T) {
	r := newRecorder()
	first := r.gate("first")
	r.takes(jobOf("sheet", "first", beside), jobOf("sheet", "second", beside))
	r.q.Drop(context.Background(), "sheet", context.Canceled)
	close(first)
	r.q.dispatcher.Going.Wait()
	if !slices.Equal(r.told, []string{"sheet", "sheet"}) {
		t.Fatalf("told of %q", r.told)
	}
}

func TestAJobWhoseAllIsTakenNeverBegins(t *testing.T) {
	r, taken := newRecorder(), &atomic.Bool{}
	takenAlong := func(label string) given {
		j := jobOf("h", label, beside)
		j.work.isTaken = taken
		return j
	}
	first := r.gate("first")
	r.takes(jobOf("h", "first", beside), takenAlong("waits as it's taken"), jobOf("h", "last", beside))
	taken.Store(true)
	r.takes(takenAlong("comes once it's taken"))
	close(first)
	r.q.dispatcher.Going.Wait()
	r.takes(takenAlong("comes as none goes"))
	r.q.dispatcher.Going.Wait()
	if ran, _ := r.got(); !slices.Equal(ran, []string{"first", "last"}) || r.q.Busy("h") {
		t.Fatalf("ran %v", ran)
	}
}

func TestAJobRunsOnlyOnceWhatItStartsWithIsWritten(t *testing.T) {
	r, standing := newRecorder(), func(d *Queue[parcels, string]) Standing { return d.JobsOf("h")[0].Standing }
	var was []Standing
	refused := errors.New("the disk is full")
	r.takes(given{work: &work{of: "h", tries: func(starts Starts) {
		was = append(was, standing(r.q))
		if err := starts(func(state.Write) error { return refused }); err != refused {
			t.Errorf("it's told %v", err)
		}
		was = append(was, standing(r.q))
		_ = starts(func(state.Write) error { return nil })
		was = append(was, standing(r.q))
	}}})
	r.q.dispatcher.Going.Wait()
	if !slices.Equal(was, []Standing{Starting, Starting, Running}) {
		t.Fatalf("it was %v", was)
	}
}

func TestAListOfJobsKeepsWhatEachWasShownAs(t *testing.T) {
	r := newRecorder()
	j := jobOf("h", "a", Way{})
	shows := func(is *string) func(state.Write) error {
		return func(w state.Write) error {
			r.q.Shows(w, "h", j.work, is)
			return nil
		}
	}
	j.work.tries = func(starts Starts) {
		_ = starts(shows(new("going")))
		was := r.q.JobsOf("h")
		_ = r.q.dispatcher.Write(context.Background(), shows(nil))
		if *was[0].Shown != "going" || r.q.JobsOf("h")[0].Shown != nil {
			t.Errorf("it was shown as %v, and now as %v", was[0].Shown, r.q.JobsOf("h")[0].Shown)
		}
	}
	r.takes(j)
	r.q.dispatcher.Going.Wait()
}

package mainloop

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/going"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type hook struct {
	name string
	way  Way
	step int
	runs func(ctx context.Context, by Fired) error
}

func (h *hook) Name() string                             { return h.name }
func (h *hook) Way() Way                                 { return h.way }
func (h *hook) Step() int                                { return h.step }
func (h *hook) Fire(ctx context.Context, by Fired) error { return h.runs(ctx, by) }

type hearsAPart struct {
	hook  *hook
	hears func() bool
}

func (t hearsAPart) Fires() Hook       { return t.hook }
func (t hearsAPart) Hears(string) bool { return t.hears == nil || t.hears() }

type recorder struct {
	*Loop
	of      sync.Mutex
	ran     []string
	started []string
	gates   map[string]chan struct{}
	also    func(id string)
	hearing map[string][]Trigger
}

func newLoop() *Loop {
	return &Loop{
		Going:      &going.Count{},
		Hearing:    func(Turn, string, func(Trigger)) {},
		Stands:     func(Hook) bool { return true },
		StuckOrNot: func(string) {},
		Between:    func(do func()) { do() },
		OverIsPart: "a change is over",
	}
}

func newRecorder() *recorder {
	r := &recorder{Loop: newLoop(), gates: map[string]chan struct{}{}, also: func(string) {}, hearing: map[string][]Trigger{}}
	r.Hearing = func(turn Turn, part string, each func(Trigger)) {
		for _, t := range r.hearing[part] {
			if t.Fires().Way().Turn == turn {
				each(t)
			}
		}
	}
	return r
}

func (r *recorder) hook(name string, turn Turn) *hook {
	return &hook{name: name, way: Way{Turn: turn}, runs: func(_ context.Context, by Fired) error {
		if len(by.Observed) == 0 {
			return r.runs(name)
		}
		return r.runs(label(by.Observed))
	}}
}

func (r *recorder) runs(id string) error {
	r.of.Lock()
	gate := r.gates[id]
	r.started = append(r.started, id)
	r.of.Unlock()
	if gate != nil {
		<-gate
	}
	r.of.Lock()
	r.ran = append(r.ran, id)
	r.of.Unlock()
	r.also(id)
	return nil
}

func (r *recorder) gate(id string) chan struct{} {
	r.of.Lock()
	defer r.of.Unlock()
	r.gates[id] = make(chan struct{})
	return r.gates[id]
}

func (r *recorder) got() []string {
	r.of.Lock()
	defer r.of.Unlock()
	return slices.Clone(r.ran)
}

func (r *recorder) has(id string) func() bool {
	return func() bool { r.of.Lock(); defer r.of.Unlock(); return slices.Contains(r.started, id) }
}

func (r *recorder) given(name, id string, turn Turn) Given { return given(r.hook(name, turn), id) }

func given(to Hook, id string) Given {
	return Given{To: to, Observed: []occurrence.Observed{{ID: id}}}
}

func label(evs []occurrence.Observed) string {
	var ids []string
	for _, ev := range evs {
		ids = append(ids, ev.ID)
	}
	return strings.Join(ids, "+")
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

func TestAHookFiredTwiceMoreWhileItsBusyRunsOnceMore(t *testing.T) {
	r := newRecorder()
	h := r.hook("asked", Anytime)
	first := r.gate("asked")
	r.Gives(t.Context(), Given{To: h, ByHand: true})
	waitFor(t, r.has("asked"))
	r.Gives(t.Context(), Given{To: h, ByHand: true})
	r.Gives(t.Context(), Given{To: h, ByHand: true})
	close(first)
	r.Going.Wait()
	if ran := r.got(); len(ran) != 2 {
		t.Fatalf("ran %d times", len(ran))
	}
}

func TestWhatsOnlyForAnIdleHookIsDroppedWhileItsBusy(t *testing.T) {
	r := newRecorder()
	h := r.hook("sensor", Anytime)
	first := r.gate("t1")
	r.Gives(t.Context(), given(h, "t1"))
	tick := given(h, "t2")
	tick.OnlyIdle = true
	if err := r.Gives(t.Context(), tick)(t.Context()); !errors.Is(err, ErrDropped) {
		t.Fatalf("while it was busy: %v", err)
	}
	close(first)
	r.Going.Wait()
	if err := r.Gives(t.Context(), tick)(t.Context()); err != nil {
		t.Fatal(err)
	}
	if ran := r.got(); !slices.Equal(ran, []string{"t1", "t2"}) {
		t.Fatalf("ran %v", ran)
	}
}

func TestAHookThatHearsEachEventAloneIsFiredOnceForEach(t *testing.T) {
	r := newRecorder()
	h := r.hook("automation", Anytime)
	h.way.EachAlone = true
	first := r.gate("1")
	r.Gives(t.Context(), given(h, "1"), given(h, "2"), given(h, "3"))
	close(first)
	r.Going.Wait()
	if ran := r.got(); !slices.Equal(ran, []string{"1", "2", "3"}) {
		t.Fatalf("ran %v", ran)
	}
}

func TestWhatsGivenToEachGoesAtOnceAndSaysHowEachWent(t *testing.T) {
	r := newRecorder()
	fails := r.hook("fails", Acting)
	fails.runs = func(context.Context, Fired) error { return errors.Join(r.runs("fails"), errGone) }
	first := r.gate("fails")
	ended := r.GivesEach(t.Context(), given(fails, "1"), r.given("works", "1", Acting))
	waitFor(t, r.has("1"))
	close(first)
	if errs := ended(t.Context()); len(errs) != 2 || !errors.Is(errs[0], errGone) || errs[1] != nil {
		t.Fatalf("each went: %v", errs)
	}
}

func TestAHookThatAsksToBeTriedAgainRunsAgainUnlessSomethingFiresItFirst(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	var mu sync.Mutex
	var ran []string
	pause := 10 * time.Millisecond
	l := newLoop()
	h := &hook{name: "h", runs: func(_ context.Context, by Fired) error {
		mu.Lock()
		defer mu.Unlock()
		ran = append(ran, label(by.Observed))
		by.Again(pause)
		return nil
	}}
	l.RunsUnder(ctx)
	runs := func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(ran) }
	l.Gives(ctx, given(h, "failed"))
	waitFor(t, func() bool { return len(runs()) >= 3 })
	mu.Lock()
	pause = time.Hour
	mu.Unlock()
	time.Sleep(50 * time.Millisecond)
	before := len(runs())
	l.Gives(ctx, given(h, "changed"))
	waitFor(t, func() bool { return len(runs()) == before+1 })
	if got := runs(); got[0] != "failed" || got[1] != "failed" || got[before] != "changed" {
		t.Fatalf("ran %v", got)
	}
	cancel()
	stopped := make(chan struct{})
	go func() { l.Going.Wait(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("stopping didn't end the wait to try again")
	}
	if got := runs(); len(got) != before+1 {
		t.Fatalf("ran again after it stopped: %v", got)
	}
}

func TestOneFiredInItsPaceLeavesItsNextTryAloneAndJoinsOneThatGoes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRecorder()
		h, failed := r.hook("opens", Acting), errors.New("it doesn't open")
		h.runs = func(_ context.Context, by Fired) error {
			by.Again(time.Hour)
			return errors.Join(r.runs(label(by.Observed)), failed)
		}
		inItsPace := given(h, "due")
		inItsPace.InItsPace = true
		goes := r.gate("first")
		first, joins := r.Gives(t.Context(), given(h, "first")), r.Gives(t.Context(), inItsPace)
		close(goes)
		if one, other := first(t.Context()), joins(t.Context()); !errors.Is(one, failed) || !errors.Is(other, failed) {
			t.Fatalf("whoever asked first got %v, and whoever joined %v", one, other)
		}
		if err := r.Gives(t.Context(), inItsPace)(t.Context()); err != nil || len(r.got()) != 1 {
			t.Fatalf("it waits to try again, and it was fired: %v, %q", err, r.got())
		}
		if err := r.Gives(t.Context(), given(h, "by hand"))(t.Context()); !errors.Is(err, failed) || len(r.got()) != 2 {
			t.Fatalf("by hand it doesn't try at once: %v, %q", err, r.got())
		}
		r.Close()
	})
}

func TestClosingTakesWhatComesWhileAHookIsBusyAndNothingAfterTheLast(t *testing.T) {
	r := newRecorder()
	last := r.gate("last")
	r.Gives(t.Context(), r.given("h", "last", Anytime))
	waitFor(t, r.has("last"))
	closed := make(chan struct{})
	go func() { r.Close(); close(closed) }()
	if err := r.Gives(t.Context(), r.given("another", "during", Acting))(t.Context()); err != nil {
		t.Fatalf("while one is busy: %v", err)
	}
	close(last)
	<-closed
	if err := r.Gives(t.Context(), r.given("h", "after", Anytime))(t.Context()); !errors.Is(err, ErrDropped) {
		t.Fatalf("once it had closed: %v", err)
	}
	if ran := r.got(); !slices.Equal(ran, []string{"during", "last"}) {
		t.Fatalf("ran %v", ran)
	}
}

func TestAHookGoesOnlyForAChangeATriggerOfItsHears(t *testing.T) {
	r := newRecorder()
	h := r.hook("acts", Acting)
	wants := true
	r.hearing["part"] = []Trigger{hearsAPart{h, func() bool { return wants }}, hearsAPart{h, nil}}
	r.hearing["another"] = []Trigger{hearsAPart{h, func() bool { return wants }}}
	for _, c := range []struct {
		part  string
		wants bool
		runs  int
	}{{"part", true, 1}, {"another", false, 1}, {"another", true, 2}, {"nobody's", true, 2}} {
		wants = c.wants
		r.Changed(t.Context(), Change{Parts: []Part{{Name: c.part}}})
		r.Going.Wait()
		if ran := r.got(); len(ran) != c.runs {
			t.Fatalf("%+v: ran %d times", c, len(ran))
		}
	}
}

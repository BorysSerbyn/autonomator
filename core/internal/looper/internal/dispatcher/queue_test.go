package dispatcher

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/going"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/state"
)

var errWasStopped = errors.New("stopped")

type works struct {
	*Queue[string]
	stop  context.CancelFunc
	heard func(turnsOf string) error
	notes sync.Mutex
	ran   []string
	over  map[string]error
	ends  map[string]chan struct{}
}

type work struct {
	of    *works
	named string
}

func (w work) Does(ctx context.Context, starts func() error) error {
	if err := starts(); err != nil {
		return err
	}
	w.of.noted(func() { w.of.ran = append(w.of.ran, w.named) })
	select {
	case <-w.of.ends[w.named]:
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

func (w work) IsOver(why error) { w.of.noted(func() { w.of.over[w.named] = why }) }

func (w *works) noted(what func()) {
	w.notes.Lock()
	defer w.notes.Unlock()
	what()
}

func working(t *testing.T, does func(w *works)) {
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithCancel(t.Context())
		var oneAtATime sync.Mutex
		w := &works{stop: stop, heard: func(string) error { return nil }, over: map[string]error{}, ends: map[string]chan struct{}{}}
		of := &Dispatcher{Going: &going.Count{}, Under: func() context.Context { return ctx }, Moved: func(string) {}, IsOver: func(string) {}, Heard: func(of string) error { return w.heard(of) },
			Write: func(_ context.Context, write func(w state.Write) error) error {
				oneAtATime.Lock()
				defer oneAtATime.Unlock()
				return write(state.Write{})
			}}
		w.Queue = NewQueue[string](of)
		does(w)
		synctest.Wait()
		stop()
		of.Stops()
		of.Going.Wait()
	})
}

func (w *works) queues(name string, way Way, held string) {
	of, _, _ := strings.Cut(name, " ")
	time.Sleep(time.Millisecond)
	w.ends[name] = make(chan struct{})
	_ = w.dispatcher.Write(context.Background(), func(by state.Write) error {
		w.Queues(by, Queued[string]{Of: of, Name: name, Way: way, Work: work{w, name}, Held: held})
		return nil
	})
	synctest.Wait()
}

func (w *works) holds(name, why string) {
	_ = w.dispatcher.Write(context.Background(), func(by state.Write) error { w.Holds(by, name, why); return nil })
	synctest.Wait()
}

func (w *works) end(name string) {
	close(w.ends[name])
	synctest.Wait()
}

func (w *works) stand() (each []string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, j := range w.listed(func(*job[string]) bool { return true }) {
		each = append(each, j.Name+" "+string(j.Standing))
	}
	return each
}

func are(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s: %q, want %q", what, got, want)
	}
}

func TestAThingRunsOnceAtATimeAndThoseThatTakeTurnsGoByWhichIsTooLateSoonest(t *testing.T) {
	working(t, func(w *works) {
		now, turns := time.Now(), func(soonestBy time.Time) Way { return Way{OneAtATime: true, SoonestBy: soonestBy} }
		w.queues("first", turns(time.Time{}), "")
		w.queues("whenever", turns(time.Time{}), "")
		w.queues("a gap", Way{OneAtATime: true, AfterOthers: true}, "")
		w.queues("late", turns(now.Add(2*time.Hour)), "")
		w.queues("soon 1", turns(now.Add(time.Hour)), "")
		w.queues("soon 2", turns(now), "")
		w.queues("alone", Way{}, "")
		are(t, "running", w.ran, []string{"first", "alone"})
		are(t, "its jobs", w.stand(), []string{"first running", "alone running", "soon 1 in line", "late in line", "whenever in line", "a gap in line", "soon 2 pending"})
		for _, name := range []string{"first", "soon 1", "soon 2", "late", "whenever", "a gap"} {
			w.end(name)
		}
		are(t, "in the end", w.ran, []string{"first", "alone", "soon 1", "soon 2", "late", "whenever", "a gap"})
	})
}

func TestWhatsHeldLetsOthersGoAndGoesOnceItsLetGo(t *testing.T) {
	working(t, func(w *works) {
		w.queues("it 1", Way{}, "it's red")
		w.queues("it 2", Way{}, "")
		are(t, "held", w.stand(), []string{"it 2 running", "it 1 held"})
		w.holds("it 1", "")
		w.end("it 2")
		are(t, "let go", w.stand(), []string{"it 1 running"})
		w.holds("it 1", "it's red")
		are(t, "once it runs", w.stand(), []string{"it 1 running"})
	})
}

func TestAJobStartsOnlyOnceThatItsAboutToIsHeardAndNotIfItsHeldOrRemovedThen(t *testing.T) {
	for does, want := range map[string]string{"nothing": "it running", "holds it": "it held", "removes it": "", "fails": "it held"} {
		t.Run(does, func(t *testing.T) {
			working(t, func(w *works) {
				w.heard = func(string) error {
					if standing := w.Jobs()[0].Standing; len(w.ran) > 0 || standing != AboutToStart {
						return nil
					}
					_ = w.dispatcher.Write(context.Background(), func(by state.Write) error {
						switch does {
						case "holds it":
							w.Holds(by, "it", "it's red")
						case "removes it":
							w.Removes(by, "it", errWasStopped)
						}
						return nil
					})
					if does == "fails" {
						return errors.New("its disk is full")
					}
					return nil
				}
				w.queues("it", Way{}, "")
				synctest.Wait()
				if got := strings.Join(w.stand(), ""); got != want || len(w.ran) > 0 != (does == "nothing") {
					t.Errorf("%q, and ran %q", got, w.ran)
				}
			})
		})
	}
}

func TestStoppingAJobEndsOneThatRunsAndRemovesOneThatWaitsAndNoOther(t *testing.T) {
	working(t, func(w *works) {
		for _, name := range []string{"it 1", "it 2", "it 3"} {
			w.queues(name, Way{}, "")
		}
		w.holds("it 3", "it's red")
		for _, name := range []string{"it 3", "it 1"} {
			if !w.Stops(context.Background(), name, errWasStopped) || !errors.Is(w.over[name], errWasStopped) {
				t.Errorf("%s ended with %v", name, w.over[name])
			}
		}
		synctest.Wait()
		are(t, "left", w.stand(), []string{"it 2 running"})
		if w.Stops(context.Background(), "it 1", errWasStopped) {
			t.Error("what's over was stopped again")
		}
	})
}

func TestWhatWaitsAsTheAppStopsIsOverAndHeardSo(t *testing.T) {
	working(t, func(w *works) {
		w.queues("it 1", Way{}, "")
		w.queues("it 2", Way{}, "")
		var heard []string
		w.heard = func(string) error {
			stand := w.stand()
			w.noted(func() { heard = append(heard, stand...) })
			return nil
		}
		w.stop()
		w.dispatcher.Stops()
		w.dispatcher.Going.Wait()
		if !slices.Contains(heard, "it 2 over") || !errors.Is(w.over["it 2"], ErrStops) || len(w.ran) != 1 || len(w.stand()) > 0 {
			t.Errorf("heard %q, over for %v, ran %q, left %q", heard, w.over["it 2"], w.ran, w.stand())
		}
	})
}

func TestWhatWasHeldAndLetGoAsItWasAboutToStartRunsToItsEnd(t *testing.T) {
	working(t, func(w *works) {
		held := false
		w.heard = func(string) error {
			if !held {
				held = true
				_ = w.dispatcher.Write(context.Background(), func(by state.Write) error {
					w.Holds(by, "it", "something's red")
					w.Holds(by, "it", "")
					return nil
				})
			}
			return nil
		}
		w.queues("it", Way{}, "")
		are(t, "once it's let go", w.stand(), []string{"it running"})
		w.end("it")
		if why, isOver := w.over["it"]; !isOver || why != nil {
			t.Errorf("it's over: %t, because %v", isOver, why)
		}
	})
}

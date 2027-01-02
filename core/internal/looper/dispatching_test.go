package looper_test

import (
	"context"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
)

type guests []string

func (gs guests) Empty() bool             { return len(gs) == 0 }
func (guests) Earliest() (at time.Time)   { return at }
func (gs guests) And(later guests) guests { return slices.Concat(gs, later) }
func (gs guests) Without(has guests) guests {
	return slices.DeleteFunc(slices.Clone(gs), func(g string) bool { return slices.Contains(has, g) })
}
func (gs guests) Latest(most int) (latest, older guests) {
	at := max(0, len(gs)-most)
	return gs[at:], gs[:at]
}

type welcome struct {
	guests
	opens           chan struct{}
	began, welcomed chan guests
}

func (w *welcome) IsFor(who guests)             { w.guests = who }
func (*welcome) NothingLeft() bool              { return false }
func (*welcome) MayBegin() bool                 { return true }
func (w *welcome) HeldUp() looper.Work[guests]  { return w }
func (*welcome) Queued(looper.Write, time.Time) {}
func (*welcome) Dropped(looper.Write, error)    {}
func (w *welcome) Does(ctx context.Context, starts looper.Starts) (left looper.Left) {
	if starts(func(looper.Write) error { w.began <- w.guests; return nil }) != nil {
		return left
	}
	select {
	case <-w.opens:
		w.welcomed <- w.guests
	case <-ctx.Done():
	}
	return left
}

func TestAHooksJobsWaitTheirTurnShowAsStateAndStopWithTheLoop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var jobs *looper.Dispatcher[guests, string]
		var bell looper.Stream[string] = "bell"
		opens, began, welcomed, stood := make(chan struct{}), make(chan guests, 10), make(chan guests, 10), make(chan []looper.Standing, 100)
		l := built(t, &house{also: func(h *house) {
			looper.Automator(h, looper.Does("welcome who rings"), func(by looper.Fired) looper.Job {
				who := guests(bell.In(by))
				return jobs.Job(h.Key(), who, looper.Way{InBatches: true}, &welcome{who, opens, began, welcomed})
			}, evaluating.Fixed([]looper.FromOutside{bell.Any()}))
			looper.Actuator(h, looper.Does("show who waits"), looper.Pace{}, func() looper.Job {
				var each []looper.Standing
				for _, j := range jobs.JobsOf(h.Key()) {
					each = append(each, j.Standing)
				}
				return looper.Do(func(context.Context) error { stood <- each; return nil })
			}, looper.ChangeToIts(h, looper.TheJobs))
		}})
		jobs = looper.NewDispatcher[guests, string](l, looper.MostJobs{Pending: 5, HeldUp: 5})
		ctx, stop := context.WithCancel(t.Context())
		l.RunsUnder(ctx)
		if _, err := l.Begins(ctx); err != nil {
			t.Fatal(err)
		}
		for _, who := range []string{"ann", "bob", "cid", "bob"} {
			_ = l.Heard(ctx, looper.Event{Stream: string(bell), Says: who})(ctx)
			synctest.Wait()
		}
		var last []looper.Standing
		for len(stood) > 0 {
			last = <-stood
		}
		if !slices.Equal(last, []looper.Standing{looper.IsRunning, looper.IsPending}) {
			t.Errorf("its jobs stand %q", last)
		}
		opens <- struct{}{}
		synctest.Wait()
		stop()
		l.Close()
		close(began)
		close(welcomed)
		if each := all(began); !slices.EqualFunc(each, []guests{{"ann"}, {"bob", "cid"}}, slices.Equal) {
			t.Errorf("it began to welcome %q", each)
		}
		if each := all(welcomed); !slices.EqualFunc(each, []guests{{"ann"}}, slices.Equal) {
			t.Errorf("it welcomed %q, though the loop stopped before it came to the others", each)
		}
	})
}

func all(said chan guests) (each []guests) {
	for is := range said {
		each = append(each, is)
	}
	return each
}

package looper_test

import (
	"context"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
)

type welcome struct {
	who      string
	opens    chan struct{}
	welcomed chan string
}

func (welcome) IsOver(error) {}

func (w welcome) Does(ctx context.Context, starts func() error) error {
	if err := starts(); err != nil {
		return err
	}
	select {
	case <-w.opens:
		w.welcomed <- w.who
	case <-ctx.Done():
	}
	return nil
}

func TestAHooksJobsAreHeardBeforeTheyStartShowAsStateAndStopWithTheLoop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var jobs *looper.Queue[string]
		var bell looper.Stream[string] = "bell"
		opens, welcomed, heard, stood := make(chan struct{}), make(chan string, 10), make(chan string, 100), make(chan []looper.Standing, 100)
		l := built(t, &house{also: func(h *house) {
			looper.Automator(h, looper.Does("welcome who rings"), func(by looper.Fired) looper.Job {
				who := bell.In(by)[0]
				return jobs.Job(func(w looper.Write) error {
					jobs.Queues(w, looper.Queued[string]{Of: h.Key(), Name: who, Work: welcome{who, opens, welcomed}})
					return nil
				})
			}, evaluating.Fixed([]looper.FromOutside{bell.Any()}))
			looper.Controller(h, looper.Does("note who comes and goes"), func(looper.Turn) (looper.Change[*house], error) {
				for _, j := range jobs.JobsOf(h.Key()) {
					if j.Standing == looper.IsAboutToStart || j.Standing == looper.IsOver {
						heard <- j.Name + " " + string(j.Standing)
					}
				}
				return nil, nil
			}, looper.ChangeToIts(h, looper.TheirTurns))
			looper.Actuator(h, looper.Does("show who waits"), looper.Pace{}, func() looper.Job {
				var each []looper.Standing
				for _, j := range jobs.JobsOf(h.Key()) {
					each = append(each, j.Standing)
				}
				return looper.Do(func(context.Context) error { stood <- each; return nil })
			}, looper.ChangeToIts(h, looper.TheJobs))
		}})
		jobs = looper.NewQueue[string](l)
		ctx, stop := context.WithCancel(t.Context())
		l.RunsUnder(ctx)
		if _, err := l.Begins(ctx); err != nil {
			t.Fatal(err)
		}
		for _, who := range []string{"ann", "bob", "cid"} {
			_ = l.Heard(ctx, bell.Saying(who)...)(ctx)
			synctest.Wait()
		}
		var last []looper.Standing
		for len(stood) > 0 {
			last = <-stood
		}
		if !slices.Equal(last, []looper.Standing{looper.IsRunning, looper.IsPending, looper.IsPending}) {
			t.Errorf("its jobs stand %q", last)
		}
		opens <- struct{}{}
		synctest.Wait()
		stop()
		l.Close()
		close(heard)
		close(welcomed)
		if each := slices.Compact(all(heard)); !slices.Equal(each[:3], []string{"ann about to start", "ann over", "bob about to start"}) || !slices.Contains(each, "bob over") || !slices.Contains(each, "cid over") {
			t.Errorf("it heard %q", each)
		}
		if each := all(welcomed); !slices.Equal(each, []string{"ann"}) {
			t.Errorf("it welcomed %q, though the loop stopped before it came to the others", each)
		}
	})
}

func all(said chan string) (each []string) {
	for is := range said {
		each = append(each, is)
	}
	return each
}

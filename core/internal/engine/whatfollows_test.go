package engine

import (
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
)

func TestACommandWaitsAMinuteForWhatItSetsOffAndACheckThatsAskedForUntilItsDone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := testApp(t)
		var takes atomic.Int64
		n := needed(a, &slow{hooks: func(_ *graph, n *slow) {
			looper.Controller(n, looper.Does("check").Within(3*time.Minute), func(looper.Turn) (looper.Change[*slow], error) {
				time.Sleep(time.Duration(takes.Load()))
				return nil, nil
			}, looper.ChangeToIts(n, "nothing"))
		}})
		g, nothing := a.graph, looper.PartOf(n.Key(), "nothing")
		must(t, g.begins(t.Context())(t.Context()))
		g.Going.Wait()
		takes.Store(int64(90 * time.Second))
		began := time.Now()
		if err := g.appliesAndSettles(t.Context(), &changeOf[*slow]{n, func(looper.Write, *slow) error { g.Moved(nothing); return nil }}); err != nil || time.Since(began) != time.Minute {
			t.Errorf("a command waited %s: %v", time.Since(began), err)
		}
		g.Going.Wait()
		began = time.Now()
		if err := g.Heard(t.Context(), looper.Event{Stream: looper.StateChanges, About: nothing})(t.Context()); err != nil || time.Since(began) != 90*time.Second {
			t.Errorf("whoever asked for the check waited %s: %v", time.Since(began), err)
		}
	})
}

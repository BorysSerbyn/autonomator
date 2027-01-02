package engine

import (
	"cmp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type tidied struct {
	probe
	tidies func()
	atMost time.Duration
	shown  *shownNow
}

func (n *tidied) Tend() {
	g := n.g
	g.judges(n, evaluating.Of2(&n.seen, g.hooksGoing(n), func(seen *string, hooks hooksGo) statustree.Verdict {
		return hooks.shownIn(statustree.Verdict{Says: said.T(*cmp.Or(seen, new(string)))})
	}))
	looper.Evaluator(n, "what's shown", evaluating.Of1(n.verdict, func(is statustree.Verdict) bool { n.shown.add(is.Says.String()); return true }))
	looper.Controller(n, looper.Does("tidy the probe").Within(n.atMost), func(looper.Turn) (looper.Change[*tidied], error) {
		if is := n.seen.Load(); is == nil || *is != "untidy" {
			return nil, nil
		}
		n.tidies()
		return func(w looper.Write, n *tidied) error { return n.seen.Holds(w, "tidy") }, nil
	}, looper.ChangeTo(n))
}

type shownNow struct {
	mu sync.Mutex
	is []string
}

func (s *shownNow) add(what string) { s.mu.Lock(); defer s.mu.Unlock(); s.is = append(s.is, what) }

func (s *shownNow) all() []string { s.mu.Lock(); defer s.mu.Unlock(); return slices.Clone(s.is) }

func untidied(t *testing.T, tidies func(), atMost time.Duration) (*tidied, *shownNow) {
	t.Helper()
	a := testApp(t)
	g, shown := a.graph, &shownNow{}
	n := needed(a, &tidied{tidies: tidies, atMost: atMost, shown: shown})
	pipelineOf(t, a)
	g.Going.Wait()
	shown.is = nil
	if err := g.apply(&changeOf[*tidied]{n, func(w looper.Write, n *tidied) error { return n.seen.Holds(w, "untidy") }}); err != nil {
		t.Fatal(err)
	}
	return n, shown
}

func TestWhatAControllerIsPuttingInOrderIsntShown(t *testing.T) {
	n, shown := untidied(t, func() { time.Sleep(300 * time.Millisecond) }, time.Minute)
	n.g.Going.Wait()
	if is := shown.all(); len(is) == 0 || slices.Contains(is, "untidy") {
		t.Fatalf("shown %q", is)
	}
}

func TestAControllerThatHangsHoldsNothingBackForLongAndShowsOnItsThing(t *testing.T) {
	ends := make(chan struct{})
	n, shown := untidied(t, func() { <-ends }, 50*time.Millisecond)
	hangs := func() bool {
		return slices.ContainsFunc(verdictNow(n).Problems, func(p problem.Problem) bool {
			return strings.Contains(p.What.String(), "tidy the probe") && strings.Contains(p.Fix.String(), "restart the daemon") && p.Severity == problem.Error && !p.Quiet
		})
	}
	until(t, "shown as it is, and that it hangs", func() bool { return slices.Contains(shown.all(), "untidy") && hangs() })
	if err := n.g.app.writes(&changeOf[*tidied]{n, func(w looper.Write, n *tidied) error { return n.seen.Holds(w, "untidy again") }}); err != nil || !hangs() {
		t.Fatalf("a command made while it hangs: %v", err)
	}
	close(ends)
	until(t, "no longer hanging", func() bool { return !hangs() })
	n.g.Going.Wait()
	if is := shown.all(); is[len(is)-1] != "tidy" {
		t.Fatalf("shown %q", is)
	}
}

func until(t *testing.T, what string, is func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !is(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("never %s", what)
		}
	}
}

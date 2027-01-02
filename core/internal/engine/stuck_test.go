package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type slow struct {
	leafOfTheApp
	tending
	hooks func(g *graph, n *slow)
}

func (*slow) Key() string  { return "slow" }
func (*slow) Name() string { return "slow" }

func (n *slow) Tend() {
	g := n.g
	n.hooks(g, n)
	g.judges(n, evaluating.Of1(g.hooksGoing(n), judgesNothing))
}

func reading(does func() error) looper.Reading[*slow] {
	return func(context.Context, looper.Fired) (looper.Change[*slow], error) { return nil, does() }
}

func saysWhatsWrong(t *testing.T, n thing, when string, says ...string) []problem.Problem {
	t.Helper()
	is := verdictNow(n).Problems
	for i, p := range is {
		if i >= len(says) || !strings.Contains(p.What.String(), says[i]) {
			t.Fatalf("%s: it has the problem %q, and should have %q", when, p.What, says)
		}
	}
	if len(is) != len(says) {
		t.Fatalf("%s: it has %d problems, and should have %q", when, len(is), says)
	}
	return is
}

func TestAHookPastItsMaximumTimeIsShownAsStuckUntilItFinishes(t *testing.T) {
	hangs := looper.Does("hang")
	for name, c := range map[string]struct {
		as     looper.Deed
		of     func(_ *graph, n *slow, d looper.Deed, runs func() error)
		atMost time.Duration
		says   string
	}{
		"a sensor": {hangs, func(_ *graph, n *slow, d looper.Deed, runs func() error) {
			looper.Sensor(n, d, reading(runs), onEventOf("nothing", ""))
		}, time.Minute, "began to hang more than 1m ago"},
		"a sensor that declares more": {hangs.Within(3 * time.Minute), func(_ *graph, n *slow, d looper.Deed, runs func() error) {
			looper.Sensor(n, d, reading(runs), onEventOf("nothing", ""))
		}, 3 * time.Minute, "began to hang more than 3m ago"},
		"a controller": {hangs, func(_ *graph, n *slow, d looper.Deed, runs func() error) {
			looper.Controller(n, d, func(looper.Turn) (looper.Change[*slow], error) { return nil, runs() }, looper.ChangeToIts(n, "nothing"))
		}, time.Minute, "began to hang more than 1m ago"},
		"an actuator": {hangs, func(_ *graph, n *slow, d looper.Deed, runs func() error) {
			looper.Actuator(n, d, looper.Pace{}, func() looper.Job {
				return looper.Do(func(context.Context) error { return runs() })
			}, looper.ChangeToIts(n, "nothing"))
		}, time.Minute, "began to hang more than 1m ago"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a, runs := testApp(t), func() error { return errors.New("it broke") }
				n := needed(a, &slow{hooks: func(g *graph, n *slow) { c.of(g, n, c.as, func() error { return runs() }) }})
				if err := ranNamed(a, "hang"); err == nil {
					t.Fatal("it didn't fail")
				}
				saysWhatsWrong(t, n, "after it failed", "can't hang: it broke")
				finishes := make(chan struct{})
				runs = func() error { <-finishes; return nil }
				waited := make(chan error, 1)
				go func() { waited <- ranNamed(a, "hang") }()
				time.Sleep(c.atMost - time.Second)
				synctest.Wait()
				saysWhatsWrong(t, n, "within its time", "can't hang: it broke")
				time.Sleep(2 * time.Second)
				synctest.Wait()
				p := saysWhatsWrong(t, n, "past its time", c.says)[0]
				if p.Severity != problem.Error || p.Quiet || !strings.Contains(p.Fix.String(), "restart the daemon") {
					t.Fatalf("shown as %+v", p)
				}
				if err := <-waited; !errors.Is(err, looper.ErrStuck) {
					t.Fatalf("whoever asked for it was told %v", err)
				}
				close(finishes)
				a.graph.Going.Wait()
				saysWhatsWrong(t, n, "once it finished")
			})
		})
	}
}

func TestAThingThatsThereAgainIsStuckWhileItsHookStillHangs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, finishes := testApp(t), make(chan struct{})
		again := func() *slow {
			return needed(a, &slow{hooks: func(g *graph, n *slow) {
				g.checks(n, wherever, looper.Does("hang"), reading(func() error { <-finishes; return nil }), onEventOf("nothing", ""))
			}})
		}
		was := again()
		if err := ranNamed(a, "hang"); !errors.Is(err, looper.ErrStuck) {
			t.Fatalf("it ended with %v", err)
		}
		hasParts(a.graph, bootGraph)
		n := again()
		if n == was {
			t.Fatal("it was never gone")
		}
		saysWhatsWrong(t, n, "there again", "began to hang")
		close(finishes)
		a.graph.Going.Wait()
		saysWhatsWrong(t, n, "once it finished")
	})
}

func TestTheStatusSaysWhatsStuckThoughItNeverFinishedSinceTheStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, finishes := testApp(t), make(chan struct{})
		g, n := a.graph, &slow{hooks: func(g *graph, n *slow) {
			g.looksEvery(n, wherever, looper.Does("hang"), reading(func() error { <-finishes; return nil }), everyHour)
		}}
		needed(a, n)
		(&daemon{live: g, pl: newPipeline(t.Context(), a)}).hearsAll(t.Context(), g.begins(t.Context()))
		is := ok(g.statusNow())(t).whole
		if app := is.all.drawn().Nodes[0]; is.grey || app.Status.Health != runstatus.HealthError {
			t.Fatalf("grey: %v, shown as %+v", is.grey, app)
		}
		close(finishes)
		g.Going.Wait()
	})
}

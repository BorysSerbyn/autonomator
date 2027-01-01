package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type slow struct {
	leafOfTheApp
	tending
	hooks func(g *graph, n *slow)
}

func (*slow) Key() string  { return "slow" }
func (*slow) Name() string { return "slow" }

func (n *slow) tend(g *graph) {
	n.hooks(g, n)
	g.judges(n, evaluating.Of1(g.hooksGoing(n), judgesNothing))
}

func reading(does func() error) changing[*slow] {
	return func(context.Context, *App, sequencer.Fired) (ownChange[*slow], error) { return nil, does() }
}

func whatsWrong(t *testing.T, n thing, when string, says ...string) []problem.Problem {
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
	hangs := does("hang")
	for name, c := range map[string]struct {
		as     deed
		of     func(g *graph, n *slow, d deed, runs func() error)
		atMost time.Duration
		says   string
	}{
		"a sensor": {hangs, func(g *graph, n *slow, d deed, runs func() error) {
			g.sensor(n, d, reading(runs), onStream("nothing"))
		}, time.Minute, "began to hang more than 1m ago"},
		"a sensor that declares more": {hangs.forAtMost(3 * time.Minute), func(g *graph, n *slow, d deed, runs func() error) {
			g.sensor(n, d, reading(runs), onStream("nothing"))
		}, 3 * time.Minute, "began to hang more than 3m ago"},
		"a controller": {hangs, func(g *graph, n *slow, d deed, runs func() error) {
			g.controller(n, d, func(context.Context, *App, tryAgain) (ownChange[*slow], error) { return nil, runs() }, changeToIts(n, "nothing"))
		}, time.Minute, "began to hang more than 1m ago"},
		"an actuator": {hangs, func(g *graph, n *slow, d deed, runs func() error) {
			g.actuator(n, d, said.T("mend it"), pace{}, func(*App) toOutside {
				return doing(func(context.Context) error { return runs() })
			}, changeToIts(n, "nothing"))
		}, time.Minute, "began to hang more than 1m ago"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a, runs := testApp(t), func() error { return errors.New("it broke") }
				n := needed(a, &slow{hooks: func(g *graph, n *slow) { c.of(g, n, c.as, func() error { return runs() }) }})
				if err := ranNamed(a, "hang"); err == nil {
					t.Fatal("it didn't fail")
				}
				whatsWrong(t, n, "after it failed", "can't hang: it broke")
				finishes := make(chan struct{})
				runs = func() error { <-finishes; return nil }
				waited := make(chan error, 1)
				go func() { waited <- ranNamed(a, "hang") }()
				time.Sleep(c.atMost - time.Second)
				synctest.Wait()
				whatsWrong(t, n, "within its time", "can't hang: it broke")
				time.Sleep(2 * time.Second)
				synctest.Wait()
				p := whatsWrong(t, n, "past its time", c.says)[0]
				if p.Severity != problem.Error || p.Quiet || !strings.Contains(p.Fix.String(), "restart the daemon") {
					t.Fatalf("shown as %+v", p)
				}
				if err := <-waited; !errors.Is(err, sequencer.ErrStuck) {
					t.Fatalf("whoever asked for it was told %v", err)
				}
				close(finishes)
				a.graph.sequencer.Going.Wait()
				whatsWrong(t, n, "once it finished")
			})
		})
	}
}

func TestAThingThatsThereAgainIsStuckWhileItsHookStillHangs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, finishes := testApp(t), make(chan struct{})
		again := func() *slow {
			return needed(a, &slow{hooks: func(g *graph, n *slow) {
				g.check(n, does("hang"), reading(func() error { <-finishes; return nil }), onStream("nothing"))
			}})
		}
		was := again()
		if err := ranNamed(a, "hang"); !errors.Is(err, sequencer.ErrStuck) {
			t.Fatalf("it ended with %v", err)
		}
		hasParts(a.graph, bootGraph)
		n := again()
		if n == was {
			t.Fatal("it was never gone")
		}
		whatsWrong(t, n, "there again", "began to hang")
		close(finishes)
		a.graph.sequencer.Going.Wait()
		whatsWrong(t, n, "once it finished")
	})
}

func TestTheStatusSaysWhatsStuckThoughItNeverFinishedSinceTheStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, finishes := testApp(t), make(chan struct{})
		g, n := a.graph, &slow{hooks: func(g *graph, n *slow) {
			g.sensor(n, does("hang"), reading(func() error { <-finishes; return nil }), every(time.Hour))
		}}
		needed(a, n)
		(&daemon{live: g}).hearsAll(t.Context(), g.sequencer.Heard(t.Context(), false, theAppStarted.to(g.theApp())...), g.begins(t.Context()))
		is := ok(g.statusNow())(t).whole
		if app := is.all.drawn().Nodes[0]; is.grey || app.Status.Health != runstatus.HealthError {
			t.Fatalf("grey: %v, shown as %+v", is.grey, app)
		}
		close(finishes)
		g.sequencer.Going.Wait()
	})
}

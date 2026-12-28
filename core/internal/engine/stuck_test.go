package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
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
	return func(context.Context, *App, dispatch.Job) (ownChange[*slow], error) { return nil, does() }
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
	const outOfDate = "may be out of date"
	hangs := does("hang")
	for name, c := range map[string]struct {
		as     deed
		of     func(g *graph, n *slow, d deed, runs func() error)
		atMost time.Duration
		says   string
		stale  bool
	}{
		"a sensor": {hangs, func(g *graph, n *slow, d deed, runs func() error) {
			g.sensor(n, d, reading(runs), onStream("nothing"))
		}, time.Minute, "began to hang more than a minute ago", true},
		"a sensor that declares more": {hangs.forAtMost(3 * time.Minute), func(g *graph, n *slow, d deed, runs func() error) {
			g.sensor(n, d, reading(runs), onStream("nothing"))
		}, 3 * time.Minute, "began to hang more than 3 minutes ago", true},
		"a controller": {hangs, func(g *graph, n *slow, d deed, runs func() error) {
			g.controller(n, d, func(context.Context, *App, tryAgain) (ownChange[*slow], error) { return nil, runs() }, changeToIts(n, "nothing"))
		}, time.Minute, "began to hang more than a minute ago", true},
		"an actuator": {hangs, func(g *graph, n *slow, d deed, runs func() error) {
			g.actuator(n, d, said.T("mend it"), pace{}, func(*App) task {
				return task{do: func(context.Context) error { return runs() }}
			}, changeToIts(n, "nothing"))
		}, time.Minute, "began to hang more than a minute ago", false},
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
				if p.Severity != problem.Error || p.Quiet || !strings.Contains(p.Fix.String(), "restart the daemon") || strings.Contains(p.What.String(), outOfDate) != c.stale {
					t.Fatalf("shown as %+v", p)
				}
				if err := <-waited; !errors.Is(err, dispatch.ErrHangs) {
					t.Fatalf("whoever asked for it was told %v", err)
				}
				close(finishes)
				a.graph.disp.Wait()
				whatsWrong(t, n, "once it finished")
			})
		})
	}
}

func TestAnActuatorThatWaitsForAStuckSensorIsntAProblemOfItsOwn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, finishes := testApp(t), make(chan struct{})
		n := needed(a, &slow{hooks: func(g *graph, n *slow) {
			g.check(n, does("check it"), reading(func() error { <-finishes; return nil }), onStream("nothing"))
			g.actuator(n, does("mend it").forAtMost(3*time.Minute), said.Text{}, pace{}, func(*App) task {
				return task{do: func(ctx context.Context) error { return g.run(ctx, n.checker) }}
			}, changeToIts(n, "nothing"))
		}})
		if err := ranNamed(a, "mend it"); !errors.Is(err, dispatch.ErrHangs) {
			t.Fatalf("it ended with %v", err)
		}
		whatsWrong(t, n, "past the sensor's time", "began to check it")
		close(finishes)
		a.graph.disp.Wait()
	})
}

func TestTheStatusSaysWhatsStuckThoughItNeverFinishedSinceTheStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, finishes := testApp(t), make(chan struct{})
		g, n := a.graph, &slow{hooks: func(g *graph, n *slow) {
			g.sensor(n, does("hang"), reading(func() error { <-finishes; return nil }), onStream("nothing"))
		}}
		needed(a, n)
		(&daemon{live: g}).readEverything(t.Context(), g.begins(t.Context()))
		is := ok(g.statusNow())(t).whole
		if app := is.all.drawn().Nodes[0]; is.grey || app.Status.Health != runstatus.HealthError {
			t.Fatalf("grey: %v, shown as %+v", is.grey, app)
		}
		close(finishes)
		g.disp.Wait()
	})
}

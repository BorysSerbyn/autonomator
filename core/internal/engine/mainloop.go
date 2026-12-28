package engine

import (
	"context"
	"errors"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/existing"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

type mainLoop struct {
	g        *graph
	welcomed map[*subscribedTo]*subscribers
	came     *newcomers
}

func (g *graph) buildsItself(boot []part) *graph {
	n := &appNode{boot: boot}
	n.exists = existing.Only(n)
	g.exists = n.exists
	g.join(n)
	loop := mainLoop{g: g, welcomed: map[*subscribedTo]*subscribers{}}
	g.writer.onceWritten(loop.heardChanges)
	keeps := n.told.keeper.on()
	_ = g.writer.apply(&changeOf[*appNode]{n, func(n *appNode) error {
		n.told.list.Store(&subscribers{of: map[statustree.Node][]trigger{n: keeps}, to: map[string][]trigger{anyPart: keeps}})
		return n.desired.holds(desired.Only(n.Key()).OnceTheySay(map[string]desired.Says{n.Key(): saidBy(n)}))
	}})
	return g
}

func (g *graph) begins(ctx context.Context) (settled func(ctx context.Context) error) {
	settled, err := g.writer.applied(ctx, &changeOf[*appNode]{g.theApp(), func(n *appNode) error {
		return errors.Join(n.running.holds(true), n.started.holds(true))
	}})
	if err != nil {
		logf("the app couldn't begin: %v", err)
	}
	return settled
}

func (l *mainLoop) heardChanges(by context.Context, said []change) (heeded func(ctx context.Context) error) {
	state := l.g.subscribedTo(string(stateChanges))
	due := dueNow{shows: l.welcomesNewcomers()}
	due.given(l.newOn(state), justSubscribed)
	var things []change
	for _, c := range said {
		of := change{c.thing(), c.to}
		if c != of {
			due.given(state.hearing(c.piece), c.piece)
		}
		if c.to != whoeverNamesIt && !slices.Contains(things, of) {
			things = append(things, of)
		}
	}
	for _, c := range things {
		due.given(state.hearing(c.piece), c.piece)
		if c.to == anyone {
			due.given(state.hearing(anyPart), c.piece)
		}
	}
	ended := l.g.disp.AwaitingWhatFollows(by, due.jobs...)
	l.g.disp.Take(due.shows...)
	return func(ctx context.Context) error {
		_ = ended(ctx)
		return ctx.Err()
	}
}

type dueNow struct{ jobs, shows []dispatch.Job }

func (d *dueNow) given(on []trigger, part string) {
	for _, t := range on {
		j, wanted := t.given(changed(part))
		if _, shows := t.hook.(*Evaluator); wanted && shows {
			d.shows = append(d.shows, j)
		} else if wanted {
			d.jobs = append(d.jobs, j)
		}
	}
}

func (l *mainLoop) newOn(to *subscribedTo) (added []trigger) {
	is, was := to.list.Load(), l.welcomed[to]
	if is != was {
		l.welcomed[to] = is
		added = is.without(was)
	}
	return added
}

func (g *graph) stillBuilds(n statustree.Node) bool {
	var missing errNotMadeYet
	return g.disp.StillBuilds() || errors.As(g.needsTakenIn(n), &missing)
}

func (l *mainLoop) welcomesNewcomers() (jobs []dispatch.Job) {
	came := l.g.theApp().came.Load()
	if came == nil || came == l.came {
		return nil
	}
	l.came = came
	for _, h := range came.hooks {
		if j, due := h.comesDue(changed(justSubscribed)); due {
			jobs = append(jobs, j)
		}
	}
	return jobs
}

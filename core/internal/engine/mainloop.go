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
	told     *tellsEvaluators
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

const aChangeOnItsWay = "a change on its way through the evaluators"

func (l *mainLoop) heardChanges(by context.Context, said []change) (heeded func(ctx context.Context) error) {
	state := l.g.subscribedTo(string(stateChanges))
	evaluators := l.g.theApp().tells.Load()
	var shows []dispatch.Job
	if evaluators != l.told {
		l.told, shows = evaluators, dueOn(evaluators.newcomers, justSubscribed)
	}
	jobs := given(l.newOn(state), changed(justSubscribed))
	var things []change
	var pieces []string
	for _, c := range said {
		if set := dueOn(evaluators.whoHears(c.piece), c.piece); len(set) > 0 {
			shows, pieces = append(shows, set...), append(pieces, c.piece)
		}
		of := change{c.thing(), c.to}
		if c != of {
			jobs = append(jobs, given(state.hearing(c.piece), changed(c.piece))...)
		}
		if c.to.hearsOfTheThing() && !slices.Contains(things, of) {
			things = append(things, of)
		}
	}
	for _, c := range things {
		jobs = append(jobs, given(state.hearing(c.piece), changed(c.piece))...)
		if c.to == anyone {
			jobs = append(jobs, given(state.hearing(anyPart), changed(c.piece))...)
		}
	}
	if len(shows) > 0 {
		l.g.onTheirWay.Enter(pieces, l.g.disp.AtRest(dispatch.Showing))
		onItsWay := partOf(theAppsKey, aChangeOnItsWay)
		shows = append(shows, given(state.hearing(onItsWay), changed(onItsWay))...)
	}
	ended := l.g.disp.AwaitingWhatFollows(by, jobs...)
	l.g.disp.Take(shows...)
	return func(ctx context.Context) error {
		_ = ended(ctx)
		return ctx.Err()
	}
}

func dueOn(hooks []Hook, part string) (jobs []dispatch.Job) {
	ev := changed(part)
	for _, h := range hooks {
		if j, due := h.comesDue(ev); due {
			jobs = append(jobs, j)
		}
	}
	return jobs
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

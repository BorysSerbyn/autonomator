package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/existing"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

type mainLoop struct {
	g        *graph
	welcomed map[*subscribedTo]*subscribers
}

func (g *graph) buildsItself(boot []part) *graph {
	n := &appNode{boot: boot}
	n.exists = existing.Only(n)
	g.exists = n.exists
	g.join(n)
	loop := mainLoop{g, map[*subscribedTo]*subscribers{}}
	g.writer.onceWritten(loop.heardChanges)
	keeps := n.told.keeper.on()
	_ = g.writer.apply(&changeOf[*appNode]{n, func(n *appNode) error {
		n.told.list.Store(&subscribers{of: map[statustree.Node][]trigger{n: keeps}, to: map[string][]trigger{anyPart: keeps}})
		return n.desired.holds(desired.Only(n.Key()).OnceTheySay(map[string]desired.Says{n.Key(): saidBy(n)}))
	}})
	return g
}

func (g *graph) begins() (settled func(ctx context.Context) error) {
	_ = g.writer.apply(&changeOf[*appNode]{g.theApp(), func(n *appNode) error { return n.running.holds(true) }})
	return g.disp.Awaiting(context.Background(), statusChanged())
}

func (l *mainLoop) heardChanges(by context.Context, said []change) (heeded func(ctx context.Context) error) {
	g := l.g
	state := g.subscribedTo(string(stateChanges))
	jobs := given(l.newOn(state), changed(justSubscribed))
	begun := g.theApp().begun()
	if latest := g.judged; latest != nil && begun {
		jobs = append(jobs, given(l.newOn(g.subscribedTo(string(theStatus))), latest.lastTaken(time.Now()))...)
	}
	shown := false
	for _, c := range said {
		shown = shown || c.to != itsOwn
		if c.to == theStatusOnly {
			continue
		}
		on := state.hearing(c.part)
		if c.to == anyone {
			on = slices.Concat(on, state.hearing(anyPart))
		}
		jobs = append(jobs, given(on, changed(c.part))...)
	}
	if shown && begun {
		jobs = append(jobs, statusChanged())
	}
	ended := g.disp.AwaitingWhatFollows(by, jobs...)
	return func(ctx context.Context) error {
		_ = ended(ctx)
		return ctx.Err()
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

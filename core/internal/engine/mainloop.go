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
	begun    bool
	welcomed map[*subscribedTo]*subscribers
}

func (g *graph) buildsItself(boot []part) *graph {
	n := &appNode{boot: boot}
	n.exists = existing.Only(n)
	g.exists = n.exists
	g.join(n)
	g.writer.onceWritten(g.heardChanges)
	keeps := n.told.keeper.on()
	_ = g.writer.apply(&changeOf[*appNode]{n, func(n *appNode) error {
		n.told.list.Store(&subscribers{of: map[string][]trigger{n.Key(): keeps}, to: map[string][]trigger{anyPart: keeps}})
		return n.desired.holds(desired.Only(n.Key()).OnceTheySay(map[string]desired.Says{n.Key(): saidBy(n)}))
	}})
	return g
}

func (g *graph) begins() (settled func(ctx context.Context) error) {
	g.writer.mu.Lock()
	defer g.writer.mu.Unlock()
	g.loop.begun = true
	waited := slices.DeleteFunc(g.theApp().told.all(), func(t trigger) bool { return t.hook.builds() })
	return g.disp.Awaiting(context.Background(), append(given(waited, changed(justSubscribed)), statusChanged())...)
}

func (g *graph) heardChanges(by context.Context, said []change) (heeded func(ctx context.Context) error) {
	state := g.subscribedTo(string(stateChanges))
	jobs := given(g.wokenNow(g.newOn(state)), changed(justSubscribed))
	if latest := g.judged; latest != nil && g.loop.begun {
		jobs = append(jobs, given(g.newOn(g.subscribedTo(string(theStatus))), latest.lastTaken(time.Now()))...)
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
		jobs = append(jobs, given(g.wokenNow(on), changed(c.part))...)
	}
	if shown && g.loop.begun {
		jobs = append(jobs, statusChanged())
	}
	ended := g.disp.AwaitingWhatFollows(by, jobs...)
	return func(ctx context.Context) error {
		_ = ended(ctx)
		return ctx.Err()
	}
}

func (g *graph) stillBuilds(n statustree.Node) bool {
	var missing errNotMadeYet
	return g.disp.StillBuilds() || errors.As(g.needsTakenIn(n), &missing)
}

func (g *graph) wokenNow(ts []trigger) []trigger {
	if g.loop.begun {
		return ts
	}
	return slices.DeleteFunc(slices.Clone(ts), func(t trigger) bool { return !t.hook.builds() })
}

func (g *graph) newOn(to *subscribedTo) (added []trigger) {
	is, was := to.list.Load(), g.loop.welcomed[to]
	if is != was {
		g.loop.welcomed[to] = is
		added = is.without(was)
	}
	return added
}

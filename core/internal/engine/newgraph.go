package engine

import (
	"context"
	"errors"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/existing"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/going"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/state"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

func newGraph() *graph {
	g := &graph{untaken: &savedUntaken{}, listsMoved: map[sequencer.Hook]bool{}, maySayOther: map[statustree.Node]bool{}, stopsFor: func(error) {}}
	g.state = state.New()
	g.state.Signals = func(by context.Context, streams []string) { g.sequencer.Takes(by, signalsOf(streams)...) }
	g.state.HandsOn = func(is state.News) { g.handsOn(g.sequencer.WaitsUnder(), is.Stream, is.Events, false) }
	g.writer = &writer{g}
	g.watching = &followed[*pushedStatus, StatusQuery, *encodedStatus]{by: g, what: []string{askWatch}, last: g.lastWatched, now: g.watchedNow, part: (*pushedStatus).partFor}
	g.evaluating = &followed[*pushedStatus, StatusQuery, *encodedStatus]{by: g, what: []string{askEvaluators}, last: neverKept[*pushedStatus], now: g.drawnFrom(func(is *pushedStatus) { is.Evaluators = g.evaluatorsFacts() }), part: (*pushedStatus).partFor, pace: drawnEvery}
	g.atWork = &followed[*pushedStatus, StatusQuery, *encodedStatus]{by: g, what: []string{askAtWork, askWatch, askAutomations, askStreams}, last: neverKept[*pushedStatus], now: g.drawnFrom(func(is *pushedStatus) { is.Automations = g.automationsFacts() }), part: (*pushedStatus).partFor, pace: drawnEvery}
	lastChange := &followed[lastChanged, struct{}, lastChanged]{by: g, what: []string{askLastChange}, last: neverKept[lastChanged], now: g.changedLast, part: allOfIt[lastChanged], pace: drawnEvery}
	g.followables = map[string]followable{askWatch: g.watching, askEvaluators: g.evaluating, askAtWork: g.atWork, askLastChange: lastChange}
	under := &going.Count{}
	g.disp = &dispatch.Dispatcher{Going: under, Tells: g.jobsMoved, Applies: func(by context.Context, change func() dispatch.Change) {
		_ = g.writer.applyFor(by, jobsChanged(change))
	}}
	g.sequencer = &sequencer.Sequencer{Going: under, Stands: g.stands, StuckOrNot: g.saysStuckOrNot, Between: g.state.Between, Changes: stateChanges, Time: itsTime, Subscribed: g.hearersMoved, WhatsOver: signalOf(partOf(theAppsKey, aChangeIsOver))}
	return g
}

func (a *App) hold(g *graph) *graph {
	g.app, a.graph = a, g
	_ = g.readSaved()
	return a.holding(g, bootGraph)
}

func (a *App) holding(g *graph, boot []part) *graph {
	g.app, a.graph = a, g
	a.Plugins.Listed = g.pluginsListed
	return g.buildsItself(boot)
}

func (g *graph) buildsItself(boot []part) *graph {
	n := &appNode{boot: boot}
	n.exists = existing.Only(n)
	g.exists = n.exists
	n.exists.Tells(func(moved []string) { g.state.Moved(append(moved, n.Key(), partOf(n.Key(), whatExists))...) })
	g.adds(n)
	comes := readWhatComesWithTheApp()
	_ = g.writer.apply(&changeOf[*appNode]{n, func(n *appNode) error {
		g.listensFromNow(all[thing](g))
		return errors.Join(n.comesWith.holds(comes), n.desired.holds(desired.Only(n.Key()).OnceTheySay(map[string]desired.Says{n.Key(): saidBy(n)})))
	}})
	return g
}

func (g *graph) looksAround(ctx context.Context) {
	_ = g.writer.apply(&changeOf[*appNode]{g.theApp(), func(n *appNode) error { return n.looks.holds(true) }})
	_ = g.sequencer.OnceBuilt(ctx)
}

func (g *graph) begins(ctx context.Context) (settled func(ctx context.Context) error) {
	settled, err := g.applies(ctx, &changeOf[*appNode]{g.theApp(), func(n *appNode) error {
		return errors.Join(n.looks.holds(true), n.running.holds(true), n.started.holds(true))
	}})
	if err != nil {
		logf("the app couldn't begin: %v", err)
	}
	return settled
}

type jobsChanged func() dispatch.Change

func (c jobsChanged) apply(*graph) error {
	is := c()
	if is.Waits != nil {
		is.Waits.Queued(is.Since)
	}
	for _, w := range is.Dropped {
		w.Dropped(is.Why)
	}
	return nil
}

package engine

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

func newGraph() *graph {
	g := &graph{untaken: &savedUntaken{}, stopsFor: func(error) {}}
	g.Loop = looper.New(looper.Kinds{Made: g.made, Why: func(err error) string { why, _ := reasonOf(err); return why }, InAWord: func(output any) string { return string(healthOf(output)) }, Log: logf})
	g.watching = &followed[*pushedStatus, StatusQuery, *encodedStatus]{by: g, what: []string{askWatch}, last: g.lastWatched, now: g.watchedNow, part: (*pushedStatus).partFor}
	g.evaluating = &followed[*pushedStatus, StatusQuery, *encodedStatus]{by: g, what: []string{askEvaluators}, last: neverKept[*pushedStatus], now: g.drawnFrom(func(is *pushedStatus) { is.Evaluators = g.evaluatorsFacts() }), part: (*pushedStatus).partFor, pace: drawnEvery}
	g.atWork = &followed[*pushedStatus, StatusQuery, *encodedStatus]{by: g, what: []string{askAtWork, askWatch, askAutomations, askStreams}, last: neverKept[*pushedStatus], now: g.drawnFrom(func(is *pushedStatus) { is.Automations = g.automationsFacts() }), part: (*pushedStatus).partFor, pace: drawnEvery}
	lastChange := &followed[lastChanged, struct{}, lastChanged]{by: g, what: []string{askLastChange}, last: neverKept[lastChanged], now: g.changedLast, part: allOfIt[lastChanged], pace: drawnEvery}
	g.followables = map[string]followable{askWatch: g.watching, askEvaluators: g.evaluating, askAtWork: g.atWork, askLastChange: lastChange}
	g.queue = looper.NewQueue[occurrence.Actual, history.Entry](g.Loop, looper.MostJobs{Pending: MostWait, HeldUp: mostHeldUp}, looper.WhyDropped{Full: errFull, GaveWay: errGaveWay, TooManyHeldUp: errTooManyHeldUp})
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
	n.comesWith.Starts(new(readWhatComesWithTheApp()))
	n.joined(g)
	if err := g.Holds(n); err != nil {
		logf("the app couldn't be built: %v", err)
	}
	return g
}

func (g *graph) begins(ctx context.Context) (settled func(ctx context.Context) error) {
	over, err := g.Begins(ctx)
	if err != nil {
		logf("the app couldn't begin: %v", err)
	}
	return aMinuteOf(over)
}

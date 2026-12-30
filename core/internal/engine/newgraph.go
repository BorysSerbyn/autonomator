package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
)

func newGraph() *graph {
	g := &graph{untaken: &savedUntaken{}, stopsFor: func(error) {}}
	g.writer = &writer{g: g, changed: make(chan struct{})}
	g.watching = &followed[*pushedStatus, StatusQuery, *encodedStatus]{by: g, what: askWatch, last: g.lastWatched, now: g.watchedNow, part: (*pushedStatus).partFor}
	g.evaluating = &followed[*pushedStatus, StatusQuery, *encodedStatus]{by: g, what: askEvaluators, last: neverKept[*pushedStatus], now: g.evaluatedNow, part: (*pushedStatus).partFor, pace: evaluatorsShownEvery}
	g.lastChange = &followed[time.Time, struct{}, time.Time]{by: g, what: askLastChange, last: neverKept[time.Time], now: g.lastChangesMoved, part: allOfIt[time.Time], pace: evaluatorsShownEvery}
	g.followables = map[string]followable{askWatch: g.watching, askEvaluators: g.evaluating, askLastChange: g.lastChange}
	g.disp = &dispatch.Dispatcher{Hook: g.named, Gone: g.notThere, StuckOrNot: g.saysStuckOrNot}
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

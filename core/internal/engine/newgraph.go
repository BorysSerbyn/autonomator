package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
)

func newGraph() *graph {
	g := &graph{untaken: &savedUntaken{}, refused: map[string]error{}, unreadable: map[string][]string{}, stopsFor: func(error) {}}
	g.writer = &writer{g: g, changed: make(chan struct{})}
	g.watching = followedAs(g.watchedNow, (*pushedStatus).partFor)
	g.evaluating = followedAs(g.evaluatedNow, (*pushedStatus).partFor)
	g.evaluating.pace = evaluatorsShownEvery
	g.lastChange = followedAs(func() (time.Time, error) { return g.theApp().lastChangeBegan(), nil }, allOfIt[time.Time])
	g.lastChange.pace = evaluatorsShownEvery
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

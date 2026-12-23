package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

const (
	readingLoginPath    = "read the login shell's PATH"
	readingWakes        = "read the wakes"
	checkingPermissions = "check permissions"
	checkingAsked       = "check a permission asked for"
	checkingSignIns     = "check sign-ins"
	checkingMCPServers  = "check MCP servers"
	checkingBackend     = "check the backend"
	recheckingBackend   = "check the backend as the settings change"
	checkingDataFolder  = "check the data folder"
	pruningHistory      = "prune history"
)

func (g *graph) controlLoops(l Layout, changes func() <-chan struct{}) *graph {
	updateWatch, wakes, requests := watchingUpdate(l), watchingWakes(), ownStream(followingRequests, g.followRequests(changes))
	g.ownRuns = []streams.Run{ownStream(watchingMyFiles, watchMyFiles(l)), updateWatch, wakes, requests}
	signIns := &kindCheck[*SignIn]{nodes: func() []*SignIn { return allKept[*SignIn](g) }, check: readSignIn}
	apps := &kindCheck[*ExternalApp]{nodes: func() []*ExternalApp { return allKept[*ExternalApp](g) }, check: readApp}
	servers := &kindCheck[*Plugin]{nodes: func() []*Plugin { return allKept[*Plugin](g) }, check: reachPlugin}
	g.elements = []statustree.Node{
		g.controller(takingFilesIn, myFiles, takeFilesIn),
		g.controller(matchingInstalls, myFiles, matchInstalls),
		g.sensor(readingWakes, onStream(wakes.Stream.Name), readWakes),
		g.sensor(checkingSignIns, every(time.Minute), signIns.sense),
		g.sensor(checkingPermissions, every(time.Minute), checkPermissions),
		g.sensor(checkingAsked, onStream(requests.Stream.Name), checkPermissions),
		g.sensor(checkingApps, every(appsEvery), apps.sense),
		g.sensor(checkingMCPServers, every(time.Minute), servers.sense),
		g.sensor(checkingBackend, every(time.Minute), readBackend),
		g.sensor(recheckingBackend, changeTo(&configFile{}), readBackend),
		g.sensor(checkingDataFolder, every(5*time.Minute), readDataFolder),
		g.sensor(checkingUsage, every(clock.TickInterval), readUsage),
		g.sensor(readingMCPEndpoint, every(clock.TickInterval), readMCPEndpoint),
		g.sensor(readingLoginPath, every(time.Hour), readLoginPath),
		g.sensor(readingRelease, every(time.Hour), readRelease),
		g.sensor(readingUpdate, onStream(updateWatch.Stream.Name), readUpdate),
		g.sensor(rereadingUpdate, every(updateReadEvery), readUpdate),
		g.controller(decidingUpdate, changeTo(&appUpdate{}), decideUpdate),
		g.controller(pruningHistory, every(time.Hour), pruneHistory),
		g.sensor(readingPings, every(time.Second), readPings),
		g.actuator(deletingSecretsOfTheGone, every(time.Hour), said.Text{}, g.deleteSecretsOfTheGone),
		g.sensor(forgettingTheGone, every(time.Hour), forgetTheGone),
	}
	g.holdElements()
	return g
}

func (g *graph) holdElements() {
	for _, n := range g.elements {
		g.hold(n)
	}
}

func (g *graph) readingHooks() []*Hook {
	var out []*Hook
	for _, e := range installed[ControlLoopElement](g) {
		for _, h := range e.ownHooks() {
			if e.Flow().In.Outside || h.Trigger() == myFiles.Trigger {
				out = append(out, h)
			}
		}
	}
	return out
}

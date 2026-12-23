package engine

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type tending struct{}

func (tending) tend(g *graph, n statustree.Node) {
	switch n := n.(type) {
	case *appUpdate:
		g.sensor(n, "read the latest release", every(time.Hour), readRelease)
		g.sensor(n, "read the update", onStream(watchingTheUpdate), readUpdate)
		n.reader = g.sensor(n, "read the update again", every(updateReadEvery), readUpdate)
		g.controller(n, "decide when to update", changeTo(n), decideUpdate)
		g.actuator(n, "install updates", changeTo(n), said.Text{}, retriedAfter(updateWaitsEvery, func() any { return n.start.Load() }, n.installs()))
	case *backendNode:
		n.checker = g.sensor(n, "check the backend", every(time.Minute), readBackend)
		g.sensor(n, "check the backend as the settings change", changeTo(g.config()), readBackend)
		n.counter = g.sensor(n, "check plan usage", every(clock.TickInterval), readUsage)
	case *loginShell:
		n.reader = g.sensor(n, "read the login shell's PATH", every(time.Hour), readLoginPath)
		n.keeper = g.actuator(n, "use the login shell's PATH", changeTo(n), said.Text{}, n.use)
	case *mcpEndpoint:
		g.sensor(n, "check the MCP connection", every(clock.TickInterval), readMCPEndpoint)
		g.actuator(n, "connect the MCP server", changeTo(n), said.T(said.Cmd("mcp", "connect")), n.connect)
	case *pingAddresses:
		g.sensor(n, "read the ping addresses", every(time.Second), readPings)
		g.actuator(n, "make the ping addresses", changeTo(n), said.Text{}, makePings)
	case *clockStream:
		g.sensor(n, "read the wakes", onStream(watchingForWakes), readWakes)
	case *permissionSystem:
		n.checker = g.sensor(n, "check permissions", every(time.Minute), checkPermissions)
		g.sensor(n, "check a permission asked for", onStream(followingRequests), checkPermissions)
	case *Permission:
		g.actuator(n, "ask for the "+n.id+" permission", changeTo(n), said.Text{}, n.asks())
	case *SignIn:
		n.checker = g.sensor(n, "check the sign-in "+n.name, every(time.Minute), n.read)
	case *Plugin:
		n.checker = g.sensor(n, "check the plugin "+n.name, every(time.Minute), n.tryReaching)
	case *ExternalApp:
		n.checker = g.sensor(n, "check the app "+n.name, every(appsEvery), n.read)
		n.keeper = g.actuator(n, "keep "+n.name+" open", changeTo(n), said.T(said.Cmd("apps", "open", n.name)), retriedAfter(appRetry, func() any { return n.asked() }, n.keepInLine))
	case *remoteNode:
		g.sensor(n, "reach "+n.name, onStream(n.following()), n.hear)
	case *dataFolder:
		n.checker = g.sensor(n, "check the data folder", every(5*time.Minute), readDataFolder)
		g.controller(n, "take in the files that changed", myFiles, takeFilesIn)
		g.controller(n, "match what's installed to its templates", myFiles, matchInstalls)
		g.controller(n, "prune history", every(time.Hour), pruneHistory)
		g.actuator(n, "delete the secrets of what's long gone", every(time.Hour), said.Text{}, deleteSecretsOfTheGone)
		g.sensor(n, "forget what's long gone", every(time.Hour), forgetTheGone)
		n.saver = g.actuator(n, "keep the state files in line", anyChange, said.Text{}, new(stateCopy).keep)
	}
}

func (tending) streams(g *graph, changes func() <-chan struct{}) []streams.Run {
	l := g.app.Layout
	return []streams.Run{ownStream(watchingMyFiles, watchMyFiles(l)), watchingUpdate(l), watchingWakes(), ownStream(followingRequests, g.followRequests(changes))}
}

func readDataFolder(_ context.Context, a *App, _ dispatch.Due) ([]Mutation, error) {
	n := a.graph.dataFolder()
	return []Mutation{foundOn(n, &n.reading, folderReading{migration: a.MigrationProblem(), leftAsIs: a.Layout.LeftAsIs(), setAside: a.Layout.setAsideKept(), secrets: a.SecretsProblems()})}, nil
}

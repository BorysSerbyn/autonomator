package engine

import (
	"context"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/pings"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type tending struct{}

func (tending) tend(g *graph, n statustree.Node) {
	if o, mine := n.(UserDefined); mine {
		kind, name, _ := strings.Cut(o.Key(), ":")
		called := kind + " " + name
		o.versions().taker = g.controller(o, "take in the file of "+called, changeTo(o), whenBehind(o.versions(), takenIn{Names: []string{name}}))
		g.controller(o, "match "+called+" to its template", changeTo(o), matchTemplate(o))
		g.actuator(o, "keep the state file of "+called, changeTo(o), said.Text{}, pace{atMostEvery: savingEvery, retryAfter: savingRetry}, keepStateFile(o))
		g.actuator(o, "delete the secrets of "+called+" once it's long gone", every(time.Hour), said.Text{}, pace{}, deleteSecretsOnceGone(o))
		g.sensor(o, "forget "+called+" once it's long gone", every(time.Hour), forgetOnceGone(o))
	}
	switch n := n.(type) {
	case *Stream:
		g.controller(n, "prune the log of stream "+n.name, every(time.Hour), pruneLog(&n.stateAndLog))
	case *appStream:
		g.stream(n, n.name, g.onceJudged(n.lines))
	case *automation:
		g.controller(n, "prune the history of automation "+n.name, every(time.Hour), n.prune)
	case *configFile:
		n.taker = g.controller(n, "take in the config file", changeTo(n), whenBehind(n.versions(), takenIn{Config: true}))
	case *notifyTool:
		g.controller(n, "prune the notifications", every(time.Hour), pruneNotices)
	case *appUpdate:
		g.stream(n, watchingTheUpdate, always(watching(g.app.Layout.UpdateProgress())))
		g.sensor(n, "read the latest release", every(time.Hour), readRelease)
		g.sensor(n, "read the update", onStream(watchingTheUpdate), readUpdate)
		n.reader = g.sensor(n, "read the update again", every(updateReadEvery), readUpdate)
		g.controller(n, "decide when to update", changeTo(n), decideUpdate)
		g.actuator(n, "install updates", changeTo(n), said.Text{}, pace{retryAfter: updateWaitsEvery, once: true}, n.install)
	case *backendNode:
		n.checker = g.sensor(n, "check the backend", every(time.Minute), readBackend)
		g.sensor(n, "check the backend as the settings change", changeTo(g.config()), readBackend)
		n.counter = g.sensor(n, "check plan usage", every(clock.TickInterval), readUsage)
		g.controller(n, "prune the week's spend", every(time.Hour), pruneSpend)
	case *loginShell:
		n.reader = g.sensor(n, "read the login shell's PATH", every(time.Hour), readLoginPath)
		n.keeper = g.actuator(n, "use the login shell's PATH", changeTo(n), said.Text{}, pace{retryAfter: loginPathAgain}, n.use)
	case *mcpEndpoint:
		g.sensor(n, "check the MCP connection", every(clock.TickInterval), readMCPEndpoint)
		g.actuator(n, "connect the MCP server", changeTo(n), said.T(said.Cmd("mcp", "connect")), pace{retryAfter: mcpEndpointEvery}, n.connect)
	case *pingAddresses:
		g.stream(n, pings.Stream.Name, g.pinging)
		g.sensor(n, "read the ping addresses", every(time.Second), readPings)
		g.actuator(n, "make the ping addresses", changeTo(n), said.Text{}, pace{retryAfter: pingIDRetry}, makePings)
	case *clockStream:
		g.stream(n, watchingForWakes, always(wakes))
		g.sensor(n, "read the wakes", onStream(watchingForWakes), readWakes)
	case *permissionSystem:
		g.stream(n, followingRequests, g.onceJudged(g.followRequests))
		n.checker = g.sensor(n, "check permissions", every(time.Minute), checkPermissions)
		g.sensor(n, "check a permission asked for", onStream(followingRequests), checkPermissions)
	case *Permission:
		g.actuator(n, "ask for the "+n.id+" permission", changeTo(n), said.Text{}, pace{once: true}, n.ask)
	case *SignIn:
		n.checker = g.sensor(n, "check the sign-in "+n.name, every(time.Minute), n.read)
	case *Plugin:
		n.checker = g.sensor(n, "check the plugin "+n.name, every(time.Minute), n.tryReaching)
		g.sensor(n, "check the plugin "+n.name+" as its sign-in changes", changeTo(&SignIn{name: n.name}), n.tryReaching)
	case *ExternalApp:
		n.checker = g.sensor(n, "check the app "+n.name, every(appsEvery), n.read)
		n.keeper = g.actuator(n, "keep "+n.name+" open", changeTo(n), said.T(said.Cmd("apps", "open", n.name)), pace{retryAfter: appRetry}, n.keepInLine)
	case *remoteNode:
		g.stream(n, n.following(), n.follow)
		g.sensor(n, "reach "+n.name, onStream(n.following()), n.hear)
	case *dataFolder:
		g.stream(n, watchingMyFiles, always(watchMyFiles(g.app.Layout)))
		n.checker = g.sensor(n, "check the data folder", every(5*time.Minute), readDataFolder)
		n.noticer = g.controller(n, "notice which files changed", myFiles, noticeFiles)
		g.controller(n, "prune the history of what's gone", every(time.Hour), pruneGoneHistory)
		g.actuator(n, "delete the state files of what's gone", changeTo(n), said.Text{}, pace{retryAfter: savingRetry}, deleteGoneStateFiles)
	}
}

func readDataFolder(_ context.Context, a *App, _ dispatch.Due) ([]Mutation, error) {
	n := a.graph.dataFolder()
	return []Mutation{foundOn(n, &n.reading, folderReading{migration: a.MigrationProblem(), leftAsIs: a.Layout.LeftAsIs(), setAside: a.Layout.setAsideKept(), secrets: a.SecretsProblems()})}, nil
}

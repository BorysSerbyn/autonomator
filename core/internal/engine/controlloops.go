package engine

import (
	"context"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/pings"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func (n *Stream) tend(g *graph) {
	g.tendInstalled(n)
	g.controller(n, "prune the log of stream "+n.name, every(time.Hour), pruneLog(&n.stateAndLog))
}

func (n *appStream) tend(g *graph) {
	g.stream(n, n.name, g.onceJudged(n.lines))
}

func (n *automation) tend(g *graph) {
	g.tendInstalled(n)
	g.controller(n, "prune the history of automation "+n.name, every(time.Hour), n.prune)
	g.sensor(n, "read the ping address of automation "+n.name, every(time.Second).onlyWhile(n.onPings), readPing(n))
	g.actuator(n, "make the ping address of automation "+n.name, changeTo(n).onlyWhile(n.onPings), said.Text{}, pace{retryAfter: pingIDRetry}, makePing(n))
}

func (n *notifyTool) tend(g *graph) {
	g.controller(n, "prune the notifications", every(time.Hour), pruneNotices)
}

func (n *appUpdate) tend(g *graph) {
	g.stream(n, watchingTheUpdate, always(watching(g.app.Layout.UpdateProgress())))
	g.sensor(n, "read the latest release", every(time.Hour), readRelease)
	g.sensor(n, "read the update", onStream(watchingTheUpdate), readUpdate)
	n.reader = g.sensor(n, "read the update again", every(updateReadEvery), readUpdate)
	g.controller(n, "decide when to update", changeTo(n), decideUpdate)
	g.actuator(n, "install updates", changeTo(n), said.Text{}, pace{}, n.install)
}

func (n *backendNode) tend(g *graph) {
	n.checker = g.sensor(n, "check the backend", every(time.Minute), readBackend)
	g.sensor(n, "check the backend as the settings change", changeTo(g.config()), readBackend)
	n.counter = g.sensor(n, "check plan usage", every(clock.TickInterval), readUsage)
	g.controller(n, "prune the week's spend", every(time.Hour), pruneSpend)
}

func (n *loginShell) tend(g *graph) {
	n.reader = g.sensor(n, "read the login shell's PATH", every(time.Hour), readLoginPath)
	n.keeper = g.actuator(n, "use the login shell's PATH", changeTo(n), said.Text{}, pace{retryAfter: loginPathAgain}, n.use)
}

func (n *mcpEndpoint) tend(g *graph) {
	n.server = g.actuator(n, "serve MCP", changeTo(n), said.T("fix what it says: it's tried again every minute"), pace{retryAfter: serveMCPAgain}, n.serve)
	g.sensor(n, "check the MCP connection", every(clock.TickInterval), readMCPEndpoint)
	g.actuator(n, "connect the MCP server", changeTo(n), said.T(said.Cmd("mcp", "connect")), pace{retryAfter: mcpEndpointEvery}, n.connect)
}

func (n *pingAddresses) tend(g *graph) {
	g.stream(n, pings.Stream.Name, g.pinging)
}

func (n *clockStream) tend(g *graph) {
	g.stream(n, watchingForWakes, always(wakes))
	g.sensor(n, "read the wakes", onStream(watchingForWakes), readWakes)
}

func (n *permissionSystem) tend(g *graph) {
	g.stream(n, followingRequests, g.onceJudged(g.followRequests))
	n.checker = g.sensor(n, "check permissions", every(time.Minute), checkPermissions)
	g.sensor(n, "check a permission asked for", onStream(followingRequests), checkPermissions)
}

func (n *Permission) tend(g *graph) {
	g.actuator(n, "ask for the "+n.id+" permission", changeTo(n), said.Text{}, pace{}, n.ask)
}

func (n *SignIn) tend(g *graph) {
	n.checker = g.sensor(n, "check the sign-in "+n.name, every(time.Minute), n.read)
}

func (n *Plugin) tend(g *graph) {
	n.checker = g.sensor(n, "check the plugin "+n.name, every(time.Minute), n.tryReaching)
	g.sensor(n, "check the plugin "+n.name+" as its sign-in changes", changeTo(&SignIn{name: n.name}), n.tryReaching)
}

func (n *ExternalApp) tend(g *graph) {
	g.tendInstalled(n)
	n.checker = g.sensor(n, "check the app "+n.name, every(appsEvery), n.read)
	n.keeper = g.actuator(n, "keep "+n.name+" open", changeTo(n), said.T(said.Cmd("apps", "open", n.name)), pace{retryAfter: appRetry}, n.keepInLine)
}

func (n *remoteNode) tend(g *graph) {
	g.stream(n, n.following(), n.follow)
	g.sensor(n, "reach "+n.name, onStream(n.following()), n.hear)
}

func (n *dataFolder) tend(g *graph) {
	g.stream(n, watchingMyFiles, always(watchMyFiles(g.app.Layout)))
	n.checker = g.sensor(n, "check the data folder", every(5*time.Minute), readDataFolder)
	n.taker = g.controller(n, "take in the files that changed", myFiles, takeFilesIn)
	g.controller(n, "prune the history of what's gone", every(time.Hour), pruneGoneHistory)
	g.actuator(n, "delete the state files of what's gone", changeTo(n), said.Text{}, pace{retryAfter: savingRetry}, deleteGoneStateFiles)
}

func (g *graph) tendInstalled(o UserDefined) {
	called := strings.Replace(o.Key(), ":", " ", 1)
	g.controller(o, "match "+called+" to its template", fileTakenInOf(o), matchTemplate(o))
	g.actuator(o, "keep the state file of "+called, changeTo(o), said.Text{}, pace{atMostEvery: savingEvery, retryAfter: savingRetry}, keepStateFile(o))
	g.actuator(o, "delete the secrets of "+called+" once it's long gone", every(time.Hour).onlyWhile(o.installed().fileMissing), said.Text{}, pace{}, deleteSecretsOnceGone(o))
	g.sensor(o, "forget "+called+" once it's long gone", every(time.Hour).onlyWhile(o.installed().fileMissing), forgetOnceGone(o))
}

func readDataFolder(_ context.Context, a *App, _ dispatch.Due) ([]Mutation, error) {
	n := a.graph.dataFolder()
	return []Mutation{foundOn(n, &n.reading, folderReading{migration: a.MigrationProblem(), leftAsIs: a.Layout.LeftAsIs(), setAside: a.Layout.setAsideKept(), secrets: a.SecretsProblems()})}, nil
}

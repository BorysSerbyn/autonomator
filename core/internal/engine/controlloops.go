package engine

import (
	"context"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/pings"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func (n *Stream) tend(g *graph) {
	g.tendInstalled(n)
	g.controller(n, does("prune the log of stream "+n.name).shortly("prune its log"), every(time.Hour), pruneLog(n, func(n *Stream) *stateAndLog { return &n.stateAndLog }))
}

func (n *appStream) tend(g *graph) {
	g.stream(n, n.name, g.onceJudged(n.lines))
}

func (n *automation) tend(g *graph) {
	g.tendInstalled(n)
	g.controller(n, does("prune the history of automation "+n.name).shortly("prune its history"), every(time.Hour), n.prune)
	g.sensor(n, does("read the ping address of automation "+n.name).shortly("read its ping address"), every(time.Minute).onlyWhile(n.onPings), readPing(n))
	g.sensor(n, does("read the new ping address of automation "+n.name).shortly("read its new ping address"), changeTo(n).onlyWhile(n.awaitsPing), readNewPing(n))
	g.check(n, does("check the folder automation "+n.name+" runs in").shortly("check its folder").shownWhen(g.onceTakenIn), every(time.Minute).onlyWhile(n.hasAFolder), n.checkFolder)
	g.sensor(n, does("check the folder automation "+n.name+" now runs in").shortly("check its new folder").shownWhen(g.onceTakenIn), changeTo(n).onlyWhile(n.unread), n.checkFolder)
	g.actuator(n, does("make the ping address of automation "+n.name).shortly("make its ping address"), changeTo(n).onlyWhile(n.onPings), said.Text{}, pace{retryAfter: pingIDRetry}, makePing(n))
}

func (n *appNode) tend(g *graph) {
	n.maker = g.controller(n, does("make what should exist").shownWhen(g.onceSettled), anAnswer, makeWhatShouldExist)
}

func (n *configFile) tend(g *graph) {
	g.taker(n, does("take in the config file").shortly(takeInIts), &dataFolder{}, takeConfig)
}

func (n *notifyTool) tend(g *graph) {
	g.controller(n, does("prune the notifications"), every(time.Hour), pruneNotices)
	g.controller(n, does("say the app was updated"), changeTo(&appUpdate{}), fileUpdateNotice)
	g.controller(n, does("forget what was last told of what's gone"), changeTo(&appNode{}), forgetToldOfGone)
}

func (n *appUpdate) tend(g *graph) {
	g.stream(n, watchingTheUpdate, always(watching(g.app.Layout.UpdateProgress())))
	g.sensor(n, does("read the latest release"), every(time.Hour), readRelease)
	g.sensor(n, does("read the update"), onStream(watchingTheUpdate), readUpdate)
	g.check(n, does("read the update again"), every(updateReadEvery), readUpdate)
	g.controller(n, does("decide when to update"), changeTo(n), decideUpdate)
	g.actuator(n, does("install updates"), changeTo(n), said.Text{}, pace{}, n.install)
}

func (n *backendNode) tend(g *graph) {
	g.check(n, does("check the backend"), every(time.Minute), readBackend)
	g.sensor(n, does("check the backend as the settings change"), changeTo(&configFile{}), readBackend)
	n.counter = g.sensor(n, does("check plan usage"), every(occurrence.TickEvery), readUsage)
	g.controller(n, does("prune the week's spend"), every(time.Hour), pruneSpend)
}

func (n *loginShell) tend(g *graph) {
	g.check(n, does("read the login shell's PATH"), every(time.Hour), readLoginPath)
	n.keeper = g.actuator(n, does("use the login shell's PATH"), changeTo(n), said.Text{}, pace{retryAfter: loginPathAgain}, n.use)
}

func (n *mcpEndpoint) tend(g *graph) {
	n.server = g.actuator(n, does("serve MCP"), changeTo(n), said.T("fix what it says: it's tried again every minute"), pace{retryAfter: serveMCPAgain}, n.serve)
	g.check(n, does("check the MCP connection"), every(occurrence.TickEvery), readMCPEndpoint)
	g.actuator(n, does("connect the MCP server"), changeTo(n), said.T(said.Cmd("mcp", "connect")), pace{retryAfter: mcpEndpointEvery}, n.connect)
}

func (n *pingAddresses) tend(g *graph) {
	g.stream(n, pings.Stream.Name, g.pinging)
}

func (n *clockStream) tend(g *graph) {
	g.stream(n, theClock, always(ticks))
	g.stream(n, watchingForWakes, always(wakes))
	g.sensor(n, does("read the wakes").shownWhen(func(bool) bool { return false }), onStream(watchingForWakes), readWakes)
}

func (n *permissionSystem) tend(g *graph) {
	g.stream(n, followingRequests, g.onceJudged(g.followRequests))
	g.check(n, does("check permissions"), every(time.Minute), checkPermissions)
	g.sensor(n, does("check a permission asked for"), onStream(followingRequests), checkPermissions)
}

func (n *Permission) tend(g *graph) {
	g.taker(n, does("take the answer about the "+n.id+" permission").shortly("take its answer"), &permissionSystem{}, takeAnswer)
	g.actuator(n, does("ask for the "+n.id+" permission").shortly("ask for it"), changeTo(n), said.Text{}, pace{}, n.ask)
}

func (n *SignIn) tend(g *graph) {
	g.check(n, does("check the sign-in "+n.name).shortly("check it"), every(time.Minute), n.read)
}

const takeInIts = "take in what's mine"

func (n *Plugin) tend(g *graph) {
	g.tendInstalled(n)
	g.check(n, does("check the plugin "+n.name).shortly("check it"), every(time.Minute), n.tryReaching)
	g.sensor(n, does("check the plugin "+n.name+" as its sign-in changes").shortly("check it as its sign-in changes"), changeTo(&SignIn{name: n.name}), n.tryReaching)
	g.sensor(n, does("check the plugin "+n.name+" as the plugin it's an account of changes").shortly("check it as its plugin changes"), changeToIts(n.accountsPlugin), n.tryReaching)
}

func (n *ExternalApp) tend(g *graph) {
	g.tendInstalled(n)
	g.check(n, does("check the app "+n.name).shortly("check it"), every(appsEvery), n.read)
	n.keeper = g.actuator(n, does("keep "+n.name+" open").shortly("keep it open"), changeTo(n), said.T(said.Cmd("apps", "open", n.name)), pace{retryAfter: appRetry}, n.keepInLine)
}

func (n *remoteNode) tend(g *graph) {
	g.stream(n, n.following(), n.follow)
	g.sensor(n, does("reach "+n.name).shortly("reach it"), onStream(n.following()), n.hear)
	g.taker(n, does("take in the remote "+n.name).shortly(takeInIts), &configFile{}, takeRemote)
}

func (n *dataFolder) tend(g *graph) {
	g.stream(n, watchingMyFiles, always(watchMyFiles(g.app.Layout)))
	g.check(n, does("check the data folder"), every(5*time.Minute), readDataFolder)
	n.looker = g.controller(n, does("look at which files are there").shownWhen(g.onceSettled), myFiles, lookAtFiles)
	g.controller(n, does("prune the history of what's gone"), every(time.Hour), pruneGoneHistory)
	g.actuator(n, does("delete the state files of what's gone"), changeTo(&appNode{}), said.Text{}, pace{retryAfter: savingRetry}, deleteGoneStateFiles)
}

func (g *graph) takesInItsFile(o definedByFile) {
	g.taker(o, does("take in the file of "+calledByKey(o)).shortly(takeInIts), &dataFolder{}, takeOwnFile(o))
}

func calledByKey(o definedByFile) string { return strings.Replace(o.Key(), ":", " ", 1) }

func (g *graph) tendInstalled(o UserDefined) {
	g.takesInItsFile(o)
	called := calledByKey(o)
	g.actuator(o, does("keep the state file of "+called).shortly("keep its state file"), changeTo(o), said.Text{}, pace{atMostEvery: savingEvery, retryAfter: savingRetry}, keepStateFile(o))
	g.actuator(o, does("delete the secrets of "+called+" once it's long gone").shortly("delete its secrets once it's long gone"), every(time.Hour).onlyWhile(o.installed().fileMissing), said.Text{}, pace{}, deleteSecretsOnceGone(o))
	g.sensor(o, does("forget "+called+" once it's long gone").shortly("forget it once it's long gone"), every(time.Hour).onlyWhile(o.installed().fileMissing), forgetOnceGone(o))
}

func readDataFolder(_ context.Context, a *App, _ dispatch.Due) (ownChange[*dataFolder], error) {
	read := folderReading{migration: a.MigrationProblem(), leftAsIs: a.Layout.LeftAsIs(), setAside: a.Layout.setAsideKept(), secrets: a.SecretsProblems()}
	return func(n *dataFolder) (bool, error) { return holds(&n.reading, read), nil }, nil
}

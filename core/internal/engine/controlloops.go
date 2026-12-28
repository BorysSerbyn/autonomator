package engine

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/pings"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func (n *Stream) tend(g *graph) {
	g.tendInstalled(n)
	g.keepsSubscribers(n, n.name, does("keep the subscribers of stream "+n.name).shortly("keep its subscribers"), func(n *Stream) *subscribedTo { return &n.subscribedTo })
	g.starts(n, g.actuator(n, does("start and stop stream "+n.name).shortly("start and stop it"), said.Text{}, pace{}, g.startsAndStops(n, n.name, n.toRun), changeBelow(n, n.whatItRunsOn)))
	g.prunes(n, does("prune the log of stream "+n.name).shortly("prune its log"), pruneLog(n, func(n *Stream) *stateAndLog { return &n.stateAndLog }))
}

func (n *appStream) tend(g *graph) {
	if n.lines != nil {
		g.stream(n, n.name, g.onceJudged(n.lines))
	} else {
		g.keepsSubscribers(n, n.name, does("keep the subscribers of "+n.name).shortly("keep its subscribers"), func(n *appStream) *subscribedTo { return &n.told })
	}
}

func (n *automation) tend(g *graph) {
	n.automates(g)
	g.tendInstalled(n)
	g.prunes(n, does("prune the history of automation "+n.name).shortly("prune its history"), n.prune)
	g.sensor(n, does("keep the place of automation "+n.name+" on the clock").shortly("keep its place on the clock"), n.keepsItsPlace, onStream(theClock)).triggers = n.movesItsPlace
	g.actuator(n, does("ask for what automation "+n.name+" catches up on").shortly("ask for what it catches up on"), said.Text{}, pace{}, n.asksToCatchUp, changeTo(n).onlyWhile(n.catchesUp))
	n.pinger = g.sensor(n, does("read the ping address of automation "+n.name).shortly("read its ping address"), n.readPing, every(time.Minute).onlyWhile(n.onPings))
	g.check(n, does("check the folder automation "+n.name+" runs in").shortly("check its folder"), n.checkFolder, every(time.Minute).onlyWhile(n.hasAFolder))
	g.actuator(n, does("make the ping address of automation "+n.name).shortly("make its ping address"), said.Text{}, pace{retryAfter: pingIDRetry}, makePing(n), changeTo(n).onlyWhile(n.onPings))
}

func (n *appNode) tend(g *graph) {
	g.keepsSubscribers(n, string(stateChanges), does("keep the subscribers of the state change"), func(n *appNode) *subscribedTo { return &n.told }, changeToIts(n, thatItBegan))
	g.actuator(n, does("stop the streams of what's gone"), said.Text{}, pace{}, g.stopStreamsOfWhatsGone, changeTo(n))
	n.decider = g.builder(n, does("keep "+whatShouldExist), keepWhatShouldExist, anyThing(n.saysAnew))
	g.builder(n, does("make "+whatShouldExist), makeWhatShouldExist, changeToIts(n, whatShouldExist))
	g.reporter(n, does("log status changes"), toLog, theStatus)
	g.reporter(n, does("notify of status changes"), g.toNotify, theStatus)
}

func (n *configFile) tend(g *graph) {
	g.taker(n, does("take in the config file").shortly(takeInIts), &dataFolder{}, takeConfig, n.rewritten(n))
}

func (n *notifyTool) tend(g *graph) {
	g.prunes(n, does("prune the notifications"), pruneNotices)
	g.controller(n, does("say the app was updated"), fileUpdateNotice, changeTo(&appUpdate{}))
	g.controller(n, does("forget what was last told of what's gone"), forgetToldOfGone, changeTo(&dataFolder{}).bringing(func(string) bool { return len(n.toldOfGone()) > 0 }), changeTo(&appNode{}))
}

func (n *appUpdate) tend(g *graph) {
	g.stream(n, watchingTheUpdate, always(watching(func() []string { return []string{g.app.Layout.UpdateProgress()} })))
	g.sensor(n, does("read the latest release"), readRelease, every(time.Hour))
	g.check(n, does("read the update"), readUpdate, every(updateReadEvery), onStream(watchingTheUpdate))
	g.controller(n, does("decide when to update"), decideUpdate, changeTo(n))
	g.actuator(n, does("install updates"), said.Text{}, pace{}, n.install, changeTo(n))
}

func (n *backendNode) tend(g *graph) {
	g.check(n, does("check the backend"), readBackend, every(time.Minute))
	n.counter = g.sensor(n, does("check plan usage"), readUsage, every(occurrence.TickEvery))
	g.prunes(n, does("prune the week's spend"), pruneSpend)
}

func (n *loginShell) tend(g *graph) {
	g.check(n, does("read the login shell's PATH"), readLoginPath, every(time.Hour))
	n.keeper = g.actuator(n, does("use the login shell's PATH"), said.Text{}, pace{retryAfter: loginPathAgain}, n.use, changeTo(n))
}

func (n *mcpEndpoint) tend(g *graph) {
	n.server = g.actuator(n, does("serve MCP"), said.T("fix what it says: it's tried again every minute"), pace{retryAfter: serveMCPAgain}, n.serve, changeTo(n))
	g.check(n, does("check the MCP connection"), readMCPEndpoint, every(occurrence.TickEvery))
	g.actuator(n, does("connect the MCP server"), said.T(said.Cmd("mcp", "connect")), pace{retryAfter: mcpEndpointEvery}, n.connect, changeTo(n))
}

func (n *pingAddresses) tend(g *graph) {
	g.stream(n, pings.Stream.Name, g.pinging, changeBelow(n, n.whatItRunsOn))
}

func (n *clockStream) tend(g *graph) {
	g.stream(n, theClock, always(ticks))
	g.stream(n, watchingForWakes, always(wakes))
	g.sensor(n, does("read the wakes"), readWakes, onStream(watchingForWakes))
	g.sensor(n, does("read the time"), readTime, onStream(theClock))
}

func (n *permissionSystem) tend(g *graph) {
	g.stream(n, followingRequests, g.onceJudged(g.followRequests))
	g.check(n, does("check permissions"), checkPermissions, every(time.Minute), onStream(followingRequests))
}

func (n *Permission) tend(g *graph) {
	g.taker(n, does("take the answer about the "+n.id+" permission").shortly("take its answer"), &permissionSystem{}, takeAnswer)
	g.actuator(n, does("ask for the "+n.id+" permission").shortly("ask for it"), said.Text{}, pace{}, n.ask, changeTo(n))
}

func (n *SignIn) tend(g *graph) {
	g.check(n, does("check the sign-in "+n.name).shortly("check it"), n.read, every(time.Minute))
}

const takeInIts = "take in what's mine"

func (n *Plugin) tend(g *graph) {
	g.tendInstalled(n)
	g.check(n, does("check the plugin "+n.name).shortly("check it"), n.tryReaching, every(time.Minute))
	g.controller(n, does("heed a new sign-in to the plugin "+n.name).shortly("heed a new sign-in"), n.heedsSignIn, changeTo(&SignIn{name: n.name}))
}

func (n *ExternalApp) tend(g *graph) {
	g.tendInstalled(n)
	g.check(n, does("check the app "+n.name).shortly("check it"), n.read, every(appsEvery))
	g.controller(n, does("heed whether "+n.name+" is needed open").shortly("heed whether it's needed open"), n.heedsNeed, whateverChanges(n, n.needMoved))
	n.keeper = g.actuator(n, does("keep "+n.name+" open").shortly("keep it open"), said.T(said.Cmd("apps", "open", n.name)), pace{retryAfter: appRetry}, n.keepInLine, changeTo(n))
}

func (n *remoteNode) tend(g *graph) {
	g.stream(n, n.following(), n.follow)
	g.sensor(n, does("reach "+n.name).shortly("reach it"), n.hear, onStream(n.following()))
	g.takesInItsFile(n)
}

func (n *dataFolder) tend(g *graph) {
	g.stream(n, watchingMyFiles, always(watchMyFiles(g.app.Layout)))
	n.versioner = g.sensor(n, does("read which version converted the data folder").shortly("read which version converted it"), readConvertedBy, every(occurrence.TickEvery))
	g.actuator(n, does("stop for the newer version that converted the data folder").shortly("stop for the newer version that converted it"), said.Text{}, pace{}, n.stopForTheNewer, changeTo(n).onlyWhile(n.convertedByNewer))
	g.check(n, does("check the data folder"), readDataFolder, every(5*time.Minute))
	n.looker = g.sensor(n, does("look at which files are there"), lookAtFiles, onStream(watchingMyFiles))
	g.prunes(n, does("prune the history of what's gone"), pruneGoneHistory)
	g.actuator(n, does("delete the state files of what's gone"), said.Text{}, pace{retryAfter: savingRetry}, deleteGoneStateFiles, changeTo(&appNode{}))
}

func (g *graph) takesInItsFile(o definedByFile) {
	g.taker(o, does("take in the file of "+calledByKey(o.Key())).shortly(takeInIts), &dataFolder{}, takeOwnFile(o), o.fromFile().rewritten(o))
}

func (g *graph) tendInstalled(o needsTrust) {
	g.takesInItsFile(o)
	called := calledByKey(o.Key())
	g.actuator(o, does("keep the state file of "+called).shortly("keep its state file"), said.Text{}, pace{atMostEvery: savingEvery, retryAfter: savingRetry}, keepStateFile(o), changeTo(o))
	g.actuator(o, does("delete the secrets of "+called+" once it's long gone").shortly("delete its secrets once it's long gone"), said.Text{}, pace{}, deleteSecretsOnceGone(o), aNewHour.onlyWhile(o.installed().fileMissing))
	g.sensor(o, does("forget "+called+" once it's long gone").shortly("forget it once it's long gone"), forgetOnceGone(o), every(time.Hour).onlyWhile(o.installed().fileMissing))
}

func readDataFolder(_ context.Context, a *App, _ dispatch.Job) (ownChange[*dataFolder], error) {
	read := folderReading{migration: a.MigrationProblem(), leftAsIs: a.Layout.LeftAsIs(), setAside: a.Layout.setAsideKept(), secrets: a.SecretsProblems()}
	return func(n *dataFolder) error { return n.reading.holds(read) }, nil
}

func (n *automation) automates(g *graph) {
	h := n.automator
	h.g, h.triggers, h.due = g, n.triggers, n.comesDue
	h.sealing(n.way, func(_ context.Context, _ *App, j dispatch.Job) (toOutside, error) {
		return toOutside{do: func(ctx context.Context, _ func(news) error) (bool, error) { return true, n.carriesOut(ctx, j) }}, nil
	})
	h.sealed.AdmittedBy(admission{n})
}

func (n *automation) triggers() []fromOutside {
	on := []fromOutside{onStream(theClock).onlyWhile(n.keepsTime), onStream(whatsAskedFor)}
	if def := n.runnable(); def != nil && def.On != nil {
		on = append(on, fromOutside{Stream: def.On.Stream, Event: def.On.Type})
	}
	return on
}

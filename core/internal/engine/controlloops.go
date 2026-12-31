package engine

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/mainloop"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/pings"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func (n *Stream) tend(g *graph) {
	g.tendInstalled(n)
	g.keepsSubscribers(n, n.name, does("keep the subscribers of stream "+n.name).shortly("keep its subscribers"), func(n *Stream) *subscribedTo { return &n.subscribedTo })
	g.starts(n, g.actuator(n, does("start and stop stream "+n.name).shortly("start and stop it"), said.Text{}, pace{}, g.startsAndStops(n, n.name, n.toRun), changeBelow(n, n.whatItRunsOn)))
	g.prunes(n, does("prune the log of stream "+n.name).shortly("prune its log"), pruneLog(n, func(n *Stream) *stateAndLog { return &n.stateAndLog }))
	g.letsGoOfWhatEnded(n, n.name, func(n *Stream) *stateAndLog { return &n.stateAndLog })
	g.judges(n, evaluating.Of5(n.readsItsFile(g, n), &n.unmoved, &n.paused, n.failing(n, n.name), g.hooksGoing(n), n.judged))
	g.describes(n, evaluating.Of5(n.status, n.file, &n.paused, n.reads(), needsOfIts(n), n.described))
	n.row = g.evaluator(n, ItsRow, evaluating.Of5(n.status, n.file, &n.unloaded, n.description, g.theApp().grey(), n.asRow))
}

func (n *appStream) tend(g *graph) {
	if n.lines != nil {
		g.stream(n, n.name, n.lines(g))
	} else {
		g.keepsSubscribers(n, n.name, does("keep the subscribers of "+n.name).shortly("keep its subscribers"), func(n *appStream) *subscribedTo { return &n.told })
	}
	g.judges(n, evaluating.Of1(g.hooksGoing(n), judgesNothing))
}

func (n *automation) tend(g *graph) {
	n.automates(g)
	g.tendInstalled(n)
	g.controller(n, does("pause automation "+n.name+" if it's due far more often than its rate").shortly("pause it if it's due too often"), n.pausesWhenDueTooOften, changeToIts(&toDoList{name: n.name}, theItems))
	n.catchesUpWhenAsked(g)
	n.pinger = g.sensor(n, does("read the ping address of automation "+n.name).shortly("read its ping address"), n.readPing, every(time.Minute).onlyWhile(evaluating.Of1(&n.definition, (*automationDefinition).hearsPings)))
	g.check(n, does("check the folder automation "+n.name+" runs in").shortly("check its folder").forAtMost(folderAnswersWithin).stuckInItsThingsWords(), n.checkFolder, every(time.Minute).onlyWhile(evaluating.Of1(&n.definition, (*automationDefinition).hasAFolder)))
	g.actuator(n, does("make the ping address of automation "+n.name).shortly("make its ping address"), said.Text{}, pace{retryAfter: pingIDRetry}, makePing(n), changeTo(n).onlyWhile(evaluating.Of1(&n.definition, (*automationDefinition).hearsPings)))
	g.judgesAutomation(n)
}

func (n *toDoList) tend(g *graph) {
	its, itsHistory := fromStateChange{part: automationKey + n.name, of: automationKey + n.name}, &runHistory{name: n.name}
	of := "automation " + n.name
	g.sensor(n, does("take in what "+of+" has to run").shortly("take in what comes"), n.takesInWhatComes, onStream(theClock)).triggers = evaluating.Of1(n.itsDefinition(), n.hearsWhatComes)
	g.actuator(n, does("ask for what "+of+" has to run").shortly("ask for what's due"), said.Text{}, pace{}, n.asksForWhatsDue, changeToIts(n, theItems), changeToIts(itsHistory, theRuns), changeToIts(itsHistory, theUnfiled))
	g.controller(n, does("settle what "+of+" ran").shortly("settle what ran"), n.settlesWhatRan, changeToIts(itsHistory, theRuns), its.bringing(func(string) bool { return n.isLeftOver() }))
	g.prunes(n, does("prune the to-do list of "+of).shortly("prune it"), n.prune)
	g.keepsStateFile(n, "the to-do list of "+of)
	g.judges(n, evaluating.Of2(&n.unfiled.why, g.hooksGoing(n), n.judged))
}

func (n *automation) catchesUpWhenAsked(g *graph) {
	its, asked := &runHistory{name: n.name}, evaluating.Of1(&n.told, (*toldOfGaps).toCatchUp)
	g.controller(n, does("settle the gaps of automation "+n.name).shortly("settle its gaps"), n.settlesItsGaps, changeToIts(its, theGaps), changeTo(n))
	g.actuator(n, does("catch up on the gaps of automation "+n.name).shortly("catch up on its gaps"), said.Text{}, pace{}, n.catchesUpOnItsGaps,
		changeTo(n).onlyWhile(asked), changeToIts(n, theJobs).onlyWhile(asked), changeToIts(its, theGaps).onlyWhile(asked), changeToIts(its, theUnfiled).onlyWhile(asked), changeToIts(&clockStream{}, theTick).onlyWhile(asked))
}

func (n *runHistory) tend(g *graph) {
	n.looker = g.controller(n, does("look back for the gaps of automation "+n.name).shortly("look back for its gaps"), n.looksBackForGaps, fromStateChange{part: automationKey + n.name, of: automationKey + n.name})
	g.controller(n, does("turn away what waits too long or is one too many for automation "+n.name).shortly("turn away what can't wait"), n.turnsAwayWhatCantWait, changeToIts(&toDoList{name: n.name}, theItems))
	g.controller(n, does("end the runs of automation "+n.name+" that a crash cut off").shortly("end what a crash cut off"), n.endsWhatACrashCutOff, changeToIts(n, theRuns))
	g.controller(n, does("look whether the history of automation "+n.name+" can be saved again").shortly("look whether it can be saved"), n.looksWhetherItCanBeSaved, changeToIts(n, theUnfiled)).pace = pace{atMostEvery: fileAgain}
	g.prunes(n, does("prune the history of automation "+n.name).shortly("prune it"), n.prune)
	g.judges(n, evaluating.Of2(&n.unfiled.why, g.hooksGoing(n), n.judged))
}

func (n *appNode) tend(g *graph) {
	g.keepsSubscribers(n, string(stateChanges), does("keep the subscribers of the state change"), func(n *appNode) *subscribedTo { return &n.told }, changeToIts(n, thatItBegan))
	g.actuator(n, does("stop the streams of what's gone"), said.Text{}, pace{}, g.stopStreamsOfWhatsGone, changeTo(n))
	n.decider = g.builder(n, does("keep "+whatShouldExist), keepWhatShouldExist, anyThing(n.saysAnew))
	g.builder(n, does("make "+whatShouldExist), makeWhatShouldExist, changeToIts(n, whatShouldExist))
	g.controller(n, does("subscribe the evaluators"), n.subscribesEvaluators, changeToIts(n, whatExists), changeToIts(n, thatItStarted))
	n.rememberer = g.controller(n, does("remember the last changes"), n.remembersWhatsOver, changeToIts(n, aChangeIsOver))
	n.rememberer.turn = mainloop.Anytime
	g.actuator(n, does("show the last changes"), said.Text{}, pace{}, showTheLastChanges, changeToIts(n, theLastChanges))
	n.keepsItsLogShort(g)
	n.judgesTheWhole(g)
	n.saysWhatDayItIs(g)
	n.gathersNotifications(g)
	n.lists(g)
	n.listsRemotes(g)
	n.listsProviders(g)
	n.saysWhatsLeftToSetUp(g)
	g.reporter(n, does(LogsTheStatus), g.toLog, outputOf(n.whole).onlyWhile(evaluating.Of1(&n.running, isKept)))
	g.reporter(n, does("show the watch"), toWhoFollows[watched](g, askWatch), outputOf(n.watched))
	g.notifications = g.letsFollow(askNotifications, n, n.notifications, g.among)
	g.letsFollow(askAutomations, n, n.hookRows, (*RowsWithRemotes[HookFacts]).part).pace = betweenLists
	g.letsFollow(askStreams, n, n.streamRows, (*RowsWithRemotes[StreamFacts]).part).pace = betweenLists
}

func (n *configFile) tend(g *graph) {
	g.taker(n, does("take in the config file").shortly(takeInIts), &dataFolder{}, takeConfig, n.rewritten(n))
	g.judges(n, evaluating.Of3(&n.content, &n.taken, g.hooksGoing(n), configJudged))
}

func (n *notifyTool) tend(g *graph) {
	g.prunes(n, does("prune the notifications"), pruneNotices)
	app := g.theApp()
	g.controller(n, does(NotifiesOfTheStatus), notifiesOfTheStatus, outputOf(app.whole).onlyWhile(evaluating.Of1(&app.running, isKept)))
	g.controller(n, does("say how a catch-up went"), saysHowCatchUpsWent, anyThing(isAnAutomation))
	g.controller(n, does("say the app was updated"), fileUpdateNotice, changeTo(&appUpdate{}))
	g.controller(n, does("forget what was last told of what's gone"), forgetToldOfGone, changeTo(&dataFolder{}).bringing(func(string) bool { return len(n.toldOfGone()) > 0 }), changeTo(&appNode{}))
	g.judges(n, evaluating.Of2(&n.why, g.hooksGoing(n), notifyToolJudged))
	g.describes(n, evaluating.Fixed(DependencyFacts{}))
}

func (n *appUpdate) tend(g *graph) {
	g.stream(n, watchingTheUpdate, always(watching(func() []string { return []string{g.app.Layout.UpdateProgress()} })))
	g.sensor(n, does("read the latest release").forAtMost(releaseReadTimeout+time.Minute), readRelease, every(time.Hour))
	g.check(n, does("read the update"), readUpdate, every(updateReadEvery), onStream(watchingTheUpdate))
	g.controller(n, does("decide when to update"), decideUpdate, changeTo(n))
	g.actuator(n, does("install updates"), said.Text{}, pace{}, n.install, changeTo(n))
	g.judges(n, evaluating.Of3(&n.attempt, g.theTime(), g.hooksGoing(n), appUpdateJudged))
	n.saysWhereItStands(g)
}

func (n *spending) tend(g *graph) {
	g.prunes(n, does("prune the week's spend"), pruneSpend)
	g.controller(n, does("count what runs cost"), n.countsWhatRunsCost, anyThing(isAHistory))
	g.judges(n, evaluating.Of2(&n.unspent.why, g.hooksGoing(n), spendingJudged))
}

func (n *loginShell) tend(g *graph) {
	g.check(n, does("read the login shell's PATH"), readLoginPath, every(time.Hour), every(time.Minute).onlyWhile(g.aProvidersCLIIsMissing()))
	n.keeper = g.actuator(n, does("use the login shell's PATH"), said.Text{}, pace{retryAfter: loginPathAgain}, n.use, changeTo(n))
	g.judges(n, evaluating.Of2(&n.read, g.hooksGoing(n), loginShellJudged))
}

func (n *mcpEndpoint) tend(g *graph) {
	g.stream(n, servingMCP, g.servesMCP).fix = said.T("fix what it says: it's tried again every few minutes")
	g.sensor(n, does("read where MCP is served"), readWhereMCPIsServed, onStream(servingMCP))
	g.check(n, does("check the MCP connection"), readMCPEndpoint, every(occurrence.TickEvery))
	g.actuator(n, does("connect the MCP server"), said.T(said.Cmd("mcp", "connect")), pace{retryAfter: mcpEndpointEvery}, n.connect, changeTo(n))
	g.judges(n, evaluating.Of1(g.hooksGoing(n), judgesNothing))
}

func (n *pingAddresses) tend(g *graph) {
	g.stream(n, pings.Stream.Name, g.pinging, changeBelow(n, n.whatItRunsOn))
	g.judges(n, evaluating.Of1(g.hooksGoing(n), judgesNothing))
}

func (n *clockStream) tend(g *graph) {
	g.stream(n, theClock, always(ticks))
	g.stream(n, watchingForWakes, always(wakes))
	g.sensor(n, does("read the wakes"), readWakes, onStream(watchingForWakes))
	g.sensor(n, does("read the time"), readTime, onStream(theClock))
	g.judges(n, evaluating.Of1(g.hooksGoing(n), judgesNothing))
}

func (n *permissionSystem) tend(g *graph) {
	g.stream(n, followingRequests, always(g.followRequests))
	g.check(n, does("check permissions"), checkPermissions, every(time.Minute), onStream(followingRequests))
	g.judges(n, evaluating.Of1(g.hooksGoing(n), judgesNothing))
}

func (n *Permission) tend(g *graph) {
	g.taker(n, does("take the answer about the "+n.id+" permission").shortly("take its answer"), &permissionSystem{}, takeAnswer)
	g.actuator(n, does("ask for the "+n.id+" permission").shortly("ask for it").forAtMost(followFor), said.Text{}, pace{}, n.ask, changeTo(n))
	g.judges(n, evaluating.Of2(&n.state, g.hooksGoing(n), n.judged))
	g.describes(n, evaluating.Of2(n.status, &n.state, n.described))
}

func (n *SignIn) tend(g *graph) {
	g.check(n, does("check the sign-in "+n.name).shortly("check it"), n.read, every(time.Minute))
	g.judges(n, evaluating.Of2(&n.state, g.hooksGoing(n), n.judged))
	g.describes(n, evaluating.Of2(n.status, &n.state, n.described))
}

const takeInIts = "take in what's mine"

func (n *Plugin) tend(g *graph) {
	g.tendInstalled(n)
	g.check(n, does("check the plugin "+n.name).shortly("check it").forAtMost(2*plugins.TrialTimeout), n.tryReaching, every(time.Minute))
	g.controller(n, does("heed a new sign-in to the plugin "+n.name).shortly("heed a new sign-in"), n.heedsSignIn, changeTo(&SignIn{name: n.name}))
	g.judges(n, evaluating.Of3(n.readsItsFile(g, n), &n.reach, g.hooksGoing(n), n.judged))
	g.describes(n, evaluating.Of3(n.status, n.file, &n.reach, n.described))
}

func (n *ExternalApp) tend(g *graph) {
	g.tendInstalled(n)
	g.check(n, does("check the app "+n.name).shortly("check it"), n.read, every(appsEvery))
	n.keeper = g.actuator(n, does("keep "+n.name+" open").shortly("keep it open").forAtMost(broughtWithin), said.T(said.Cmd("apps", "open", n.name)), pace{retryAfter: appRetry}, n.keepInLine, changeTo(&configFile{}), changeBelow(n, n.mayBeKeptOpenFor), changeTo(n))
	g.judges(n, evaluating.Of5(n.readsItsFile(g, n), &n.running, &n.claims, &g.theApp().comesWith, g.hooksGoing(n), n.judged))
	g.describes(n, evaluating.Of4(n.status, n.file, &n.running, &n.claims, n.described))
}

func (n *Dataset) tend(g *graph) {
	g.tendInstalled(n)
	g.check(n, does("check the dataset "+n.name).shortly("check it").forAtMost(looksWithin), n.checkFiles, every(time.Minute))
	n.tidier = g.actuator(n, does("tidy the dataset "+n.name).shortly("tidy it").forAtMost(looksWithin), said.T("let the app write there, and it's tried again by itself"), pace{retryAfter: tidiesAgain}, n.tidies, changeTo(n))
	g.actuator(n, does("convert what's in the dataset "+n.name).shortly("convert what's in it").forAtMost(looksWithin+ConvertsWithin+time.Minute), n.convertFix(), pace{}, n.converts, changeTo(n))
	g.judges(n, evaluating.Of3(n.readsItsFile(g, n), &n.files, g.hooksGoing(n), n.judged))
	g.describes(n, evaluating.Of3(n.status, n.file, &n.files, n.described))
}

func (n *remoteNode) tend(g *graph) {
	g.stream(n, n.following(), n.follow)
	g.sensor(n, does("reach "+n.name).shortly("reach it"), n.hear, onStream(n.following()))
	g.takesInItsFile(n)
	g.judges(n, evaluating.Of6(&n.definition, &n.unloaded, &n.taken, &n.state, g.theTime(), g.hooksGoing(n), n.judged))
}

func (n *providerNode) tend(g *graph) {
	g.takesInItsFile(n)
	g.keepsStateFile(n, "provider "+n.name)
	n.tendsItself(g)
	n.set = g.evaluator(n, HowItsSet, evaluating.Of4(&n.definition, &n.unloaded, &n.taken, &n.paused, howAProviderIsSet))
	g.judges(n, evaluating.Of5(n.set, &n.reading, &n.served, &n.usage, g.hooksGoing(n), n.judged))
	n.row = g.evaluator(n, ItsRow, n.asRow())
	g.describes(n, evaluating.Fixed(DependencyFacts{}))
}

func (n *dataFolder) tend(g *graph) {
	g.stream(n, watchingMyFiles, always(watchMyFiles(g.app.Layout)))
	n.versioner = g.sensor(n, does("read which version converted the data folder").shortly("read which version converted it"), readConvertedBy, every(occurrence.TickEvery))
	g.actuator(n, does("stop for the newer version that converted the data folder").shortly("stop for the newer version that converted it"), said.Text{}, pace{}, n.stopForTheNewer, changeTo(n).onlyWhile(evaluating.Of1(&n.newer, isKept)))
	g.check(n, does("check the data folder"), readDataFolder, every(5*time.Minute))
	n.looker = g.sensor(n, does("look at which files are there"), lookAtFiles, onStream(watchingMyFiles))
	g.actuator(n, does("delete the state files of what's gone"), said.Text{}, pace{retryAfter: savingRetry}, deleteGoneStateFiles, changeTo(&appNode{}))
	g.judges(n, evaluating.Of4(&n.newer, &n.converted, &n.reading, g.hooksGoing(n), dataFolderJudged))
}

func (g *graph) takesInItsFile(o definedByFile) {
	g.taker(o, does("take in the file of "+calledByKey(o.Key())).shortly(takeInIts), &dataFolder{}, takeOwnFile(o), o.fromFile().rewritten(o))
}

func (g *graph) keepsStateFile(o savedThing, called string) {
	g.actuator(o, does("keep the state file of "+called).shortly("keep its state file"), said.Text{}, pace{atMostEvery: savingEvery, retryAfter: savingRetry}, keepStateFile(o), changeTo(o))
}

func (g *graph) tendInstalled(o needsTrust) {
	g.takesInItsFile(o)
	called := calledByKey(o.Key())
	g.keepsStateFile(o, called)
	g.actuator(o, does("delete the secrets of "+called+" once it's long gone").shortly("delete its secrets once it's long gone"), said.Text{}, pace{}, deleteSecretsOnceGone(o), aNewHour.onlyWhile(evaluating.Of1(&o.installed().fileGone, isKept)))
	g.sensor(o, does("forget "+called+" once it's long gone").shortly("forget it once it's long gone"), forgetOnceGone(o), every(time.Hour).onlyWhile(evaluating.Of1(&o.installed().fileGone, isKept)))
}

func readDataFolder(_ context.Context, a *App, _ mainloop.Fired) (ownChange[*dataFolder], error) {
	read := folderReading{setAside: a.Layout.setAsideKept(), secrets: a.SecretsProblems()}
	return func(n *dataFolder) error { return n.reading.holds(read) }, nil
}

func (n *automation) automates(g *graph) {
	h := n.automator
	h.g, h.eachAlone, h.triggers = g, true, evaluating.Fixed([]fromOutside{onStream(whatsAskedFor)})
	h.act = func(_ context.Context, _ *App, by mainloop.Fired) (toOutside, error) {
		return toOutside{job: n.jobFor(whatsAsked(by.Observed[0]))}, nil
	}
}

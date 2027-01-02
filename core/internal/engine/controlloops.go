package engine

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/pings"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/outside"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func (n *Stream) tend(g *graph) {
	g.tendInstalled(n)
	g.prunes(n, does("prune the log of stream "+n.name).shortly("prune its log"), pruneLog(n, func(n *Stream) *stateAndLog { return &n.stateAndLog }))
	g.judges(n, evaluating.Of6(n.readsItsFile(g, n), &n.unmoved, &n.paused, &n.read, n.whoListensNow(), g.hooksGoing(n), n.judged))
	g.describes(n, evaluating.Of5(n.status, n.file, &n.paused, &n.read, needsOfIts(n), n.described))
	n.row = g.evaluator(n, ItsRow, evaluating.Of5(n.status, n.file, &n.unloaded, n.description, g.theApp().grey(), n.asRow))
	g.runs(n, "it", does("start and stop stream "+n.name).shortly("start and stop it"), func(n *Stream) *streamGoal { return &n.goal }, n.shouldRun(), n.opens)
	g.polls(n)
}

func (n *appStream) tend(g *graph) {
	if n.from != nil {
		g.loggedStream(n, n.name, n.from(g))
	}
	g.judges(n, evaluating.Of1(g.hooksGoing(n), judgesNothing))
}

func (n *automation) tend(g *graph) {
	g.asksToExist(n, state.PartOf(n.Key(), theJobs))
	n.automates(g)
	g.tendInstalled(n)
	n.keepsSinceWhenItsOn(g)
	n.makesUpForWhatItMissed(g)
	n.catchesUpWhenAsked(g)
	g.looksEvery(n, does("read the ping address of automation "+n.name).shortly("read its ping address"), n.readPing, everyMinute.onlyWhile(evaluating.Of1(&n.definition, (*automationDefinition).hearsPings))).outdatedWhile(n.awaitsPing)
	g.check(n, does("check the folder automation "+n.name+" runs in").shortly("check its folder").forAtMost(folderAnswersWithin).stuckInItsThingsWords().locally(), n.checkFolder, everyMinute.onlyWhile(evaluating.Of1(&n.definition, (*automationDefinition).hasAFolder))).outdatedWhile(n.folderUnchecked)
	g.actuator(n, does("make the ping address of automation "+n.name).shortly("make its ping address"), said.Text{}, pace{retryAfter: pingIDRetry}, n.makesItsPing, changeTo(n).onlyWhile(evaluating.Of1(&n.definition, (*automationDefinition).hearsPings)))
	g.covers(n, howCatchUpsWent, changeToWhatIts(n, &n.caughtUp))
	g.judgesAutomation(n)
	g.controller(n, does("say that automation "+n.name+" still owes something once it may run").shortly("say it still owes something once it may run"), n.saysItStillOwes, outputOf(n.status))
}

func (n *automation) automates(g *graph) {
	h := n.automator
	h.g, h.node, h.triggers, h.act = g, n, evaluating.Of1(&n.definition, n.hearsWhatsInItsFile), n.runsForWhatItHears
}

func (n *automation) makesUpForWhatItMissed(g *graph) {
	its := &runHistory{name: n.name}
	n.runsMissed = g.actuator(n, does("run what automation "+n.name+" missed").shortly("run what it missed"), said.Text{}, pace{}, n.runsWhatItMissed,
		g.covers(n, changeToIts(n, "what it may have missed").shownAsOf(its), changeToIts(n, stillOwes), changeToIts(n, theJobs), changeToIts(its, theRuns), changeToIts(its, theUnfiled)))
}

func (n *automation) catchesUpWhenAsked(g *graph) {
	its := &runHistory{name: n.name}
	told, asked := evaluating.Of1(&n.told, (*toldOfGaps).anything), evaluating.Of1(&n.told, (*toldOfGaps).toCatchUp)
	g.controller(n, does("settle the gaps of automation "+n.name).shortly("settle its gaps"), n.settlesItsGaps, g.covers(n, changeToIts(n, "what settles its gaps").shownAsOf(its), changeTo(n), changeToIts(its, theGaps)).onlyWhile(told))
	n.runsGaps = g.actuator(n, does("catch up on the gaps of automation "+n.name).shortly("catch up on its gaps"), said.Text{}, pace{}, n.catchesUpOnItsGaps,
		g.covers(n, changeToIts(n, "what it may catch up on").shownAsOf(its), changeTo(n), changeToIts(n, stillOwes), changeToIts(n, theJobs), changeToIts(its, theGaps), changeToIts(its, theUnfiled)).onlyWhile(asked))
}

func (n *runHistory) tend(g *graph) {
	n.looker = g.controller(n, does("look back for the gaps of automation "+n.name).shortly("look back for its gaps"), n.looksBackForGaps, fromStateChange{part: automationKey + n.name, of: automationKey + n.name})
	of := &automation{}
	of.name = n.name
	g.controller(n, does("turn away what automation "+n.name+" won't run").shortly("turn away what it won't run"), n.turnsAwayWhatWontRun, g.covers(n, changeToIts(n, "what it may not run any more").shownAsOf(of), changeToIts(of, theJobs), changeToIts(of, stillOwes), changeTo(of)))
	g.controller(n, does("end the runs of automation "+n.name+" that a crash cut off").shortly("end what a crash cut off"), n.endsWhatACrashCutOff, changeToIts(n, theRuns))
	g.controller(n, does("look whether the history of automation "+n.name+" can be saved again").shortly("look whether it can be saved"), n.looksWhetherItCanBeSaved, changeToIts(n, theUnfiled)).pace = pace{atMostEvery: fileAgain}
	g.prunes(n, does("prune the history of automation "+n.name).shortly("prune it"), n.prune)
	g.covers(n, whatRunsCost, changeToWhatIts(n, &n.costing))
	g.judges(n, evaluating.Of2(&n.unfiled.why, g.hooksGoing(n), n.judged))
}

func (n *appNode) tend(g *graph) {
	n.keeper = g.controls(n, sequencer.Builder, does("keep the subscriptions"), deciding[*appNode](n.keepsTheSubscriptions).once(), changeToIts(n, whoseListsMoved))
	g.actuator(n, does("stop the streams of what's gone"), said.Text{}, pace{}, g.stopStreamsOfWhatsGone, changeTo(n))
	n.decider = g.builder(n, does("keep "+whatShouldExist), keepWhatShouldExist, changeToIts(n, whatsAskedToExist))
	n.maker = g.builder(n, does("make "+whatShouldExist), makeWhatShouldExist(n, g.listensToWhatCame), changeToIts(n, whatShouldExist))
	g.controller(n, does("say who still owes something after its turn"), n.saysWhoStillOwes, changeToIts(&clockStream{}, theTick))
	n.rememberer = g.controls(n, sequencer.Unawaited, does("remember the last changes"), deciding[*appNode](n.remembersWhatsOver).once(), changeToIts(n, aChangeIsOver))
	g.actuator(n, does("show the last changes"), said.Text{}, pace{}, g.showsWhoFollows(askEvaluators, askLastChange), changeToIts(n, theLastChanges))
	g.actuator(n, does("show the jobs"), said.Text{}, pace{}, g.showsWhoFollows(askAtWork, askLastChange), changeToIts(n, theJobs))
	n.keepsItsLogShort(g)
	n.appKeepers = g.evaluator(n, "what may keep an app open", g.whatMayKeepApps())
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
	g.taker(n, does("take in the config file").shortly(takeInIts), n.takeConfig, g.fileOf(n))
	g.judges(n, evaluating.Of3(&n.content, &n.taken, g.hooksGoing(n), configJudged))
}

func (n *notifyTool) tend(g *graph) {
	g.prunes(n, does("prune the notifications"), n.pruneNotices)
	app := g.theApp()
	g.controller(n, does(NotifiesOfTheStatus), n.notifiesOfTheStatus, outputOf(app.whole).onlyWhile(evaluating.Of1(&app.running, isKept)))
	g.controller(n, does("say how a catch-up went"), n.saysHowCatchUpsWent, howCatchUpsWent)
	g.controller(n, does("say the app was updated"), n.fileUpdateNotice, changeTo(&appUpdate{}))
	g.controller(n, does("forget what was last told of what's gone"), n.forgetToldOfGone, g.covers(n, changeToIts(n, "what may be gone").shownAsOf(&appNode{}), changeToIts(&dataFolder{}, whichAreUnread), changeToIts(&appNode{}, whatExists)))
	g.judges(n, evaluating.Of2(&n.why, g.hooksGoing(n), notifyToolJudged))
	g.describes(n, evaluating.Fixed(DependencyFacts{}))
}

func (n *appUpdate) tend(g *graph) {
	g.stream(n, watchingTheUpdate, always(watching(func() []string { return []string{g.app.Layout.UpdateProgress()} })))
	g.looksEvery(n, does("read the latest release").forAtMost(releaseReadTimeout+time.Minute), n.readRelease, everyHour)
	g.check(n, does("read the update").locally(), n.readUpdate, everyTick, onStream(watchingTheUpdate))
	g.controller(n, does("decide when to update"), n.decideUpdate, changeTo(n))
	g.actuator(n, does("install updates"), said.Text{}, pace{}, n.install, changeTo(n))
	g.judges(n, evaluating.Of3(&n.attempt, g.theTime(), g.hooksGoing(n), appUpdateJudged))
	n.saysWhereItStands(g)
}

func (n *spending) tend(g *graph) {
	g.prunes(n, does("prune the week's spend"), n.pruneSpend)
	g.controller(n, does("count what runs cost"), n.countsWhatRunsCost, whatRunsCost)
	g.judges(n, evaluating.Of2(&n.unspent.why, g.hooksGoing(n), spendingJudged))
}

func (n *loginShell) tend(g *graph) {
	g.check(n, does("read the login shell's PATH"), readLoginPath, everyHour.notBefore(g.looks()), everyMinute.onlyWhile(g.aProvidersCLIIsMissing()).notBefore(g.looks()))
	n.keeper = g.actuator(n, does("use the login shell's PATH"), said.Text{}, pace{retryAfter: loginPathAgain}, n.use, changeToWhatIts(n, &n.read))
	g.judges(n, evaluating.Of2(&n.read, g.hooksGoing(n), loginShellJudged))
}

func (n *mcpEndpoint) tend(g *graph) {
	g.stream(n, servingMCP, g.servesMCP()).fix = said.T("fix what it says: it's tried again every few minutes")
	g.sensor(n, does("read where MCP is served"), readWhereMCPIsServed, onStream(servingMCP))
	g.check(n, does("check the MCP connection"), n.readMCPEndpoint, everyTick)
	g.actuator(n, does("connect the MCP server"), said.T(said.Cmd("mcp", "connect")), pace{retryAfter: mcpEndpointEvery}, n.connect, changeTo(n))
	g.judges(n, evaluating.Of1(g.hooksGoing(n), judgesNothing))
}

func (n *pingAddresses) tend(g *graph) {
	g.loggedStream(n, pings.Stream.Name, g.pinging(n))
	g.judges(n, evaluating.Of1(g.hooksGoing(n), judgesNothing))
}

func (n *clockStream) tend(g *graph) {
	g.stream(n, clockTicks, always(ticks)).doing = tellingTheTime
	g.stream(n, itsTime, always(timesUp(occurrence.TickEvery, time.Minute, 5*time.Minute, time.Hour))).doing = tellingTheTime
	g.stream(n, eachSecond, reads(evaluating.State(state.PartOf(n.Key(), itsListeners), func() bool { return len(g.sequencer.WhoHears(eachSecond)) > 0 }), func(bool) outside.Bringing[time.Duration] { return timesUp(time.Second) })).doing = tellingTheTime
	g.stream(n, watchingForWakes, always(wakes))
	g.sensor(n, does("read the wakes"), readWakes, onStream(watchingForWakes))
	g.sensor(n, does("read the time"), readTime, onStream(theClock))
	g.judges(n, evaluating.Of1(g.hooksGoing(n), judgesNothing))
}

func (n *permissionSystem) tend(g *graph) {
	g.stream(n, followingRequests, always(g.followRequests))
	g.check(n, does("check permissions").locally(), checkPermissions, everyMinute, onStream(followingRequests))
	g.judges(n, evaluating.Of1(g.hooksGoing(n), judgesNothing))
}

func (n *Permission) tend(g *graph) {
	g.taker(n, does("take the answer about the "+n.id+" permission").shortly("take its answer"), takeAnswer, changeTo(&permissionSystem{}))
	g.actuator(n, does("ask for the "+n.id+" permission").shortly("ask for it").forAtMost(followFor), said.Text{}, pace{}, n.ask, changeTo(n))
	g.judges(n, evaluating.Of2(&n.state, g.hooksGoing(n), n.judged))
	g.describes(n, evaluating.Of2(n.status, &n.state, n.described))
}

func (n *SignIn) tend(g *graph) {
	g.check(n, does("check the sign-in "+n.name).shortly("check it").locally(), n.read, everyMinute).outdatedWhile(n.isToBeRead)
	g.judges(n, evaluating.Of2(&n.state, g.hooksGoing(n), n.judged))
	g.describes(n, evaluating.Of2(n.status, &n.state, n.described))
}

const takeInIts = "take in what's mine"

func (n *Plugin) tend(g *graph) {
	g.tendInstalled(n)
	g.check(n, does("check the plugin "+n.name).shortly("check it").forAtMost(2*plugins.TrialTimeout), n.tryReaching, everyMinute)
	g.controller(n, does("heed a new sign-in to the plugin "+n.name).shortly("heed a new sign-in"), n.heedsSignIn, changeTo(&SignIn{name: n.name}))
	g.judges(n, evaluating.Of3(n.readsItsFile(g, n), &n.reach, g.hooksGoing(n), n.judged))
	g.describes(n, evaluating.Of3(n.status, n.file, &n.reach, n.described))
}

func (n *ExternalApp) tend(g *graph) {
	g.tendInstalled(n)
	g.check(n, does("check the app "+n.name).shortly("check it"), n.read, everyTick, everySecond.onlyWhile(evaluating.Of1(&n.goal, (*appGoal).isUnmet)).heardOnlyIf(n.mayHaveJustMoved)).outdatedWhile(n.isToBeRead)
	g.judges(n, evaluating.Of5(n.readsItsFile(g, n), &n.running, &n.claims, &g.theApp().comesWith, g.hooksGoing(n), n.judged))
	g.describes(n, evaluating.Of4(n.status, n.file, &n.running, &n.claims, n.described))
	n.decider = g.goalOf(n, "whether it should be open", n.shouldBe(n.keptOpenByEach()), func(n *ExternalApp) *state.NamedValue[appGoal] { return &n.goal })
	n.keeper = g.actuator(n, does("keep "+n.name+" open").shortly("keep it open").forAtMost(broughtWithin), said.T(said.Cmd("apps", "open", n.name)), pace{retryAfter: appRetry}, n.comesInLine, changeToWhatIts(n, &n.goal))
}

func (n *Dataset) tend(g *graph) {
	g.tendInstalled(n)
	g.check(n, does("check the dataset "+n.name).shortly("check it").forAtMost(looksWithin), n.checkFiles, everyMinute).outdatedWhile(n.isToBeLookedAt)
	g.actuator(n, does("tidy the dataset "+n.name).shortly("tidy it").forAtMost(looksWithin), said.T("let the app write there, and it's tried again by itself"), pace{retryAfter: tidiesAgain}, n.tidies, changeTo(n))
	g.actuator(n, does("convert what's in the dataset "+n.name).shortly("convert what's in it").forAtMost(looksWithin+ConvertsWithin+time.Minute), n.convertFix(), pace{}, n.converts, changeTo(n))
	g.judges(n, evaluating.Of3(n.readsItsFile(g, n), &n.files, g.hooksGoing(n), n.judged))
	g.describes(n, evaluating.Of3(n.status, n.file, &n.files, n.described))
}

func (n *remoteNode) tend(g *graph) {
	g.stream(n, n.following(), n.follows(g.settings()))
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
	g.looksEvery(n, does("read which version converted the data folder").shortly("read which version converted it"), n.readConvertedBy, everyTick)
	g.actuator(n, does("stop, to start again once the data folder can be converted, or as the version that did").shortly("stop, to start again converted"), said.Text{}, pace{}, n.stopToStartAgain, changeTo(n).onlyWhile(evaluating.Of2(&n.newer, &n.canGoOn, func(newer *error, goes *bool) bool { return newer != nil || goes != nil })))
	g.check(n, does("check the data folder").locally(), n.readDataFolder, everyFiveMinutes)
	n.looker = g.sensor(n, does("look at which files are there"), n.lookAtFiles, everyFiveMinutes.onlyWhile(evaluating.Of1(&n.converted, isKept)), onStream(watchingMyFiles), itsFiles.about(n.Key()), aCheck.about(theAppsKey))
	g.actuator(n, does("delete the state files of what's gone"), said.Text{}, pace{retryAfter: savingRetry}, n.deleteGoneStateFiles, changeTo(&appNode{}))
	g.judges(n, evaluating.Of4(&n.newer, &n.converted, &n.reading, g.hooksGoing(n), dataFolderJudged))
}

func (g *graph) takesInItsFile(o definedByFile) {
	g.taker(o, does("take in the file of "+calledByKey(o.Key())).shortly(takeInIts), takeOwnFile(o), g.fileOf(o))
}

func (g *graph) keepsStateFile(o savedThing, called string) {
	g.actuator(o, does("keep the state file of "+called).shortly("keep its state file"), said.Text{}, pace{atMostEvery: savingEvery, retryAfter: savingRetry}, keepStateFile(o), changeTo(o))
}

func (g *graph) tendInstalled(o needsTrust) {
	g.takesInItsFile(o)
	called := calledByKey(o.Key())
	g.keepsStateFile(o, called)
	g.actuator(o, does("delete the secrets of "+called+" once it's long gone").shortly("delete its secrets once it's long gone"), said.Text{}, pace{}, deleteSecretsOnceGone(o), aNewHour.onlyWhile(evaluating.Of1(&o.installed().fileGone, isKept)))
	g.looksEvery(o, does("forget "+called+" once it's long gone").shortly("forget it once it's long gone"), forgetOnceGone(o), everyHour.onlyWhile(evaluating.Of1(&o.installed().fileGone, isKept)))
}

func (n *dataFolder) readDataFolder(_ context.Context, _ sequencer.Fired) (ownChange[*dataFolder], error) {
	a := n.g.app
	read := folderReading{setAside: a.Layout.setAsideKept(), secrets: a.SecretsProblems()}
	return func(w state.Write, n *dataFolder) error { return n.reading.Holds(w, read) }, nil
}

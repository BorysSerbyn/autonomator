package engine

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/pings"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func (n *Stream) Tend() {
	g := n.g
	g.tendInstalled(n)
	g.prunes(n, looper.Does("prune the log of stream "+n.name).Shortly("prune its log"), pruneLog(n, func(n *Stream) *stateAndLog { return &n.stateAndLog }))
	g.judges(n, evaluating.Of6(n.readsItsFile(n), &n.unmoved, &n.paused, &n.read, n.whoListensNow(), g.hooksGoing(n), n.judged))
	g.describes(n, evaluating.Of5(n.status, n.file, &n.paused, &n.read, needsOfIts(n), n.described))
	n.row = looper.Evaluator(n, ItsRow, evaluating.Of5(n.status, n.file, &n.unloaded, n.description, g.theApp().grey(), n.asRow))
	n.runs = runs(n, n.name, "it", looper.Does("start and stop stream "+n.name).Shortly("start and stop it"), n.shouldRun(), n.opens)
	n.polls()
}

func (n *appStream) Tend() {
	g := n.g
	if n.from != nil {
		g.loggedStream(n, n.name, n.from(g))
	}
	g.judges(n, evaluating.Of1(g.hooksGoing(n), judgesNothing))
}

func (n *automation) Tend() {
	g := n.g
	n.ImpliesByIts(theJobs)
	n.automates()
	g.tendInstalled(n)
	n.keepsSinceWhenItsOn()
	n.makesUpForWhatItMissed()
	n.catchesUpWhenAsked()
	g.looksEvery(n, wherever, looper.Does("read the ping address of automation "+n.name).Shortly("read its ping address"), n.readPing, everyMinute.OnlyWhile(evaluating.Of1(&n.definition, (*automationDefinition).hearsPings))).outdatedWhile(n.awaitsPing)
	checksFolder := g.checks(n, here, looper.Does("check the folder automation "+n.name+" runs in").Shortly("check its folder").Within(folderAnswersWithin).Noting(itsThingSaysItsStuck), n.checkFolder, everyMinute.OnlyWhile(evaluating.Of1(&n.definition, (*automationDefinition).hasAFolder)))
	checksFolder.outdatedWhile(n.folderUnchecked)
	looper.Actuator(n, looper.Does("make the ping address of automation "+n.name).Shortly("make its ping address"), looper.Pace{RetryAfter: pingIDRetry}, n.makesItsPing, looper.ChangeTo(n).OnlyWhile(evaluating.Of1(&n.definition, (*automationDefinition).hearsPings)))
	looper.Covers(n, howCatchUpsWent, looper.ChangeToWhatIts(n, &n.caughtUp))
	g.judgesAutomation(n)
	n.holdsWhatCantRun()
}

func (n *automation) automates() {
	n.automator = looper.Automator(n, looper.Does(n.name), n.runsForWhatItHears, evaluating.Of1(&n.definition, n.hearsWhatsInItsFile))
}

func (n *automation) makesUpForWhatItMissed() {
	its := &runHistory{name: n.name}
	n.runsMissed = looper.Actuator(n, looper.Does("run what automation "+n.name+" missed").Shortly("run what it missed"), looper.Pace{}, n.runsWhatItMissed,
		looper.Covers(n, looper.ChangeToIts(n, "what it may have missed").ShownAsOf(its), looper.ChangeToIts(n, stillOwes), looper.ChangeToIts(n, HowItsSet), looper.ChangeToIts(n, theJobs), looper.ChangeToIts(its, theRuns), looper.ChangeToIts(its, theUnfiled)))
}

func (n *automation) holdsWhatCantRun() {
	its, app := &runHistory{name: n.name}, n.g.theApp()
	looper.Controller(n, looper.Does("hold the runs of automation "+n.name+" while they can't start, and let them go once they can").Shortly("hold its runs while they can't start"), n.holdsItsJobs,
		looper.Covers(n, looper.ChangeToIts(n, "what its runs wait for").ShownAsOf(n), looper.ChangeToIts(n, TheStatus), looper.ChangeToWhatIts(app, &app.heardAll), looper.ChangeToIts(n, theJobs), looper.ChangeToIts(n, stillOwes), looper.ChangeTo(n), looper.ChangeToIts(its, theUnfiled), looper.ChangeToIts(its, theGaps)))
}

func (n *automation) catchesUpWhenAsked() {
	its := &runHistory{name: n.name}
	told, asked := evaluating.Of1(&n.told, (*toldOfGaps).anything), evaluating.Of1(&n.told, (*toldOfGaps).toCatchUp)
	looper.Controller(n, looper.Does("settle the gaps of automation "+n.name).Shortly("settle its gaps"), n.settlesItsGaps, looper.Covers(n, looper.ChangeToIts(n, "what settles its gaps").ShownAsOf(its), looper.ChangeTo(n), looper.ChangeToIts(its, theGaps)).OnlyWhile(told))
	n.runsGaps = looper.Actuator(n, looper.Does("catch up on the gaps of automation "+n.name).Shortly("catch up on its gaps"), looper.Pace{}, n.catchesUpOnItsGaps,
		looper.Covers(n, looper.ChangeToIts(n, "what it may catch up on").ShownAsOf(its), looper.ChangeTo(n), looper.ChangeToIts(n, stillOwes), looper.ChangeToIts(n, theJobs), looper.ChangeToIts(its, theGaps), looper.ChangeToIts(its, theUnfiled)).OnlyWhile(asked))
}

func (n *runHistory) Tend() {
	g := n.g
	of := &automation{}
	of.name = n.name
	n.looker = looper.Controller(n, looper.Does("look back for the gaps of automation "+n.name).Shortly("look back for its gaps"), n.looksBackForGaps, looper.ChangeTo(of))
	looper.Controller(n, looper.Does("turn away what automation "+n.name+" won't run").Shortly("turn away what it won't run"), n.turnsAwayWhatWontRun, looper.Covers(n, looper.ChangeToIts(n, "what it may not run any more").ShownAsOf(of), looper.ChangeToIts(of, theJobs), looper.ChangeToIts(of, stillOwes), looper.ChangeTo(of)))
	looper.Controller(n, looper.Does("put on record what automation "+n.name+" runs").Shortly("put its runs on record"), n.putsItsRunsOnRecord, looper.ChangeToIts(of, looper.TheirTurns))
	looper.Controller(n, looper.Does("end the runs of automation "+n.name+" that a crash cut off").Shortly("end what a crash cut off"), n.endsWhatACrashCutOff, looper.ChangeToIts(n, theRuns))
	looper.Controller(n, looper.Does("look whether the history of automation "+n.name+" can be saved again").Shortly("look whether it can be saved").Paced(looper.Pace{AtMostEvery: fileAgain}), n.looksWhetherItCanBeSaved, looper.ChangeToIts(n, theUnfiled))
	g.prunes(n, looper.Does("prune the history of automation "+n.name).Shortly("prune it"), n.prune)
	looper.Covers(n, whatRunsCost, looper.ChangeToWhatIts(n, &n.costing))
	g.judges(n, evaluating.Of2(&n.unfiled.why, g.hooksGoing(n), n.judged))
}

func (n *appNode) Tend() {
	g := n.g
	looper.Controller(n, looper.Does("say who still owes something after its turn"), n.saysWhoStillOwes, looper.ChangeToIts(&clockStream{}, theTick))
	n.KeepsTheLastChanges(g.whatReachesThem)
	looper.Actuator(n, looper.Does("show the last changes"), looper.Pace{}, g.showsWhoFollows(askEvaluators, askLastChange), looper.ChangeToIts(n, looper.TheLastChanges))
	looper.Actuator(n, looper.Does("show the jobs"), looper.Pace{}, g.showsWhoFollows(askAtWork, askLastChange), looper.ChangeToIts(n, theJobs))
	n.keepsItsLogShort()
	n.appKeepers = looper.Evaluator(n, "what may keep an app open", g.whatMayKeepApps())
	n.judgesTheWhole(g)
	n.saysWhatDayItIs(g)
	n.gathersNotifications(g)
	n.lists(g)
	n.listsRemotes(g)
	n.listsProviders(g)
	n.saysWhatsLeftToSetUp(g)
	looper.Reporter(n, looper.Does(LogsTheStatus), g.toLog, looper.OutputOf(n.whole).OnlyWhile(n.HasBegun()))
	looper.Reporter(n, looper.Does("show the watch"), toWhoFollows[watched](g, askWatch), looper.OutputOf(n.watched))
	g.notifications = g.letsFollow(askNotifications, n, n.notifications, g.among)
	g.letsFollow(askAutomations, n, n.hookRows, (*RowsWithRemotes[HookFacts]).part).pace = betweenLists
	g.letsFollow(askStreams, n, n.streamRows, (*RowsWithRemotes[StreamFacts]).part).pace = betweenLists
}

func (n *configFile) Tend() {
	g := n.g
	takesItIn(n, looper.Does("take in the config file").Shortly(takeInIts), n.takeConfig, g.fileOf(n))
	g.judges(n, evaluating.Of3(&n.content, &n.taken, g.hooksGoing(n), configJudged))
}

func (n *notifyTool) Tend() {
	g := n.g
	g.prunes(n, looper.Does("prune the notifications"), n.pruneNotices)
	app := g.theApp()
	looper.Controller(n, looper.Does(NotifiesOfTheStatus), n.notifiesOfTheStatus, looper.OutputOf(app.whole).OnlyWhile(app.HasBegun()))
	looper.Controller(n, looper.Does("say how a catch-up went"), n.saysHowCatchUpsWent, howCatchUpsWent)
	looper.Controller(n, looper.Does("say the app was updated"), n.fileUpdateNotice, looper.ChangeTo(&appUpdate{}))
	looper.Controller(n, looper.Does("forget what was last told of what's gone"), n.forgetToldOfGone, looper.Covers(n, looper.ChangeToIts(n, "what may be gone").ShownAsOf(&appNode{}), looper.ChangeToIts(&dataFolder{}, whichAreUnread), looper.ChangeToIts(&appNode{}, looper.WhatExists)))
	g.judges(n, evaluating.Of2(&n.why, g.hooksGoing(n), notifyToolJudged))
	g.describes(n, evaluating.Fixed(DependencyFacts{}))
}

func (n *appUpdate) Tend() {
	g := n.g
	g.stream(n, watchingTheUpdate, always(watching(func() []string { return []string{g.app.Layout.UpdateProgress()} })))
	g.looksEvery(n, wherever, looper.Does("read the latest release").Within(releaseReadTimeout+time.Minute), n.readRelease, everyHour)
	g.checks(n, here, looper.Does("read the update"), n.readUpdate, everyTick, watchingTheUpdate.Any())
	looper.Controller(n, looper.Does("decide when to update"), n.decideUpdate, looper.ChangeTo(n))
	looper.Actuator(n, looper.Does("install updates"), looper.Pace{}, n.install, looper.ChangeTo(n))
	g.judges(n, evaluating.Of3(&n.attempt, g.theTime(), g.hooksGoing(n), appUpdateJudged))
	n.saysWhereItStands(g)
}

func (n *spending) Tend() {
	g := n.g
	g.prunes(n, looper.Does("prune the week's spend"), n.pruneSpend)
	looper.Controller(n, looper.Does("count what runs cost"), n.countsWhatRunsCost, whatRunsCost)
	g.judges(n, evaluating.Of2(&n.unspent.why, g.hooksGoing(n), spendingJudged))
}

func (n *loginShell) Tend() {
	g := n.g
	g.checks(n, wherever, looper.Does("read the login shell's PATH"), readLoginPath, everyHour.NotBefore(g.theApp().MayLook()), everyMinute.OnlyWhile(g.aProvidersCLIIsMissing()).NotBefore(g.theApp().MayLook()))
	n.keeper = looper.Actuator(n, looper.Does("use the login shell's PATH"), looper.Pace{RetryAfter: loginPathAgain}, n.use, looper.ChangeToWhatIts(n, &n.read))
	g.judges(n, evaluating.Of2(&n.read, g.hooksGoing(n), loginShellJudged))
}

func (n *mcpEndpoint) Tend() {
	g := n.g
	g.stream(n, servingMCP, g.servesMCP()).fix = said.T("fix what it says: it's tried again every few minutes")
	looper.Sensor(n, looper.Does("read where MCP is served"), readWhereMCPIsServed, servingMCP.Any())
	g.checks(n, wherever, looper.Does("check the MCP connection"), n.readMCPEndpoint, everyTick)
	looper.Actuator(n, looper.Does("connect the MCP server").Noting(fixedBy(said.T(said.Cmd("mcp", "connect")))), looper.Pace{RetryAfter: mcpEndpointEvery}, n.connect, looper.ChangeTo(n))
	g.judges(n, evaluating.Of1(g.hooksGoing(n), judgesNothing))
}

func (n *pingAddresses) Tend() {
	g := n.g
	g.loggedStream(n, pings.Stream.Name, g.pinging(n))
	g.judges(n, evaluating.Of1(g.hooksGoing(n), judgesNothing))
}

func (n *clockStream) Tend() {
	g := n.g
	g.stream(n, clockTicks, always(ticks)).doing = tellingTheTime
	g.stream(n, looper.ItsTime, always(timesUp(occurrence.TickEvery, time.Minute, 5*time.Minute, time.Hour))).doing = tellingTheTime
	g.stream(n, eachSecond, reads(evaluating.State(looper.PartOf(n.Key(), looper.WhoListensToIt), func() bool { return len(g.WhoListensTo(string(eachSecond))) > 0 }), func(bool) looper.Bringing[time.Duration] { return timesUp(time.Second) })).doing = tellingTheTime
	g.stream(n, watchingForWakes, always(wakes))
	looper.Sensor(n, looper.Does("read the wakes"), readWakes, watchingForWakes.Any())
	looper.Sensor(n, looper.Does("read the time"), readTime, clockTicks.Any())
	g.judges(n, evaluating.Of1(g.hooksGoing(n), judgesNothing))
}

func (n *permissionSystem) Tend() {
	g := n.g
	g.stream(n, followingRequests, always(g.followRequests))
	g.checks(n, here, looper.Does("check permissions"), checkPermissions, everyMinute, followingRequests.Any())
	g.judges(n, evaluating.Of1(g.hooksGoing(n), judgesNothing))
}

func (n *Permission) Tend() {
	g := n.g
	takesItIn(n, looper.Does("take the answer about the "+n.id+" permission").Shortly("take its answer"), takeAnswer, looper.ChangeTo(&permissionSystem{}))
	looper.Actuator(n, looper.Does("ask for the "+n.id+" permission").Shortly("ask for it").Within(followFor), looper.Pace{}, n.ask, looper.ChangeTo(n))
	g.judges(n, evaluating.Of2(&n.state, g.hooksGoing(n), n.judged))
	g.describes(n, evaluating.Of2(n.status, &n.state, n.described))
}

func (n *SignIn) Tend() {
	g := n.g
	g.checks(n, here, looper.Does("check the sign-in "+n.name).Shortly("check it"), n.read, everyMinute).outdatedWhile(n.isToBeRead)
	g.judges(n, evaluating.Of2(&n.state, g.hooksGoing(n), n.judged))
	g.describes(n, evaluating.Of2(n.status, &n.state, n.described))
}

const takeInIts = "take in what's mine"

func (n *Plugin) Tend() {
	g := n.g
	g.tendInstalled(n)
	g.checks(n, wherever, looper.Does("check the plugin "+n.name).Shortly("check it").Within(2*plugins.TrialTimeout), n.tryReaching, everyMinute)
	looper.Controller(n, looper.Does("heed a new sign-in to the plugin "+n.name).Shortly("heed a new sign-in"), n.heedsSignIn, looper.ChangeTo(&SignIn{name: n.name}))
	g.judges(n, evaluating.Of3(n.readsItsFile(n), &n.reach, g.hooksGoing(n), n.judged))
	g.describes(n, evaluating.Of3(n.status, n.file, &n.reach, n.described))
}

func (n *ExternalApp) Tend() {
	g := n.g
	g.tendInstalled(n)
	g.checks(n, wherever, looper.Does("check the app "+n.name).Shortly("check it"), n.read, everyTick, everySecond.OnlyWhile(evaluating.Of1(&n.goal, (*appGoal).isUnmet)).OnlyIf(n.mayHaveJustMoved)).outdatedWhile(n.isToBeRead)
	g.judges(n, evaluating.Of5(n.readsItsFile(n), &n.running, &n.claims, &g.theApp().comesWith, g.hooksGoing(n), n.judged))
	g.describes(n, evaluating.Of4(n.status, n.file, &n.running, &n.claims, n.described))
	n.decider = looper.Decides(n, goal(n, "whether it should be open"), n.shouldBe(n.keptOpenByEach()), &n.goal)
	n.keeper = looper.Actuator(n, looper.Does("keep "+n.name+" open").Shortly("keep it open").Within(broughtWithin).Noting(fixedBy(said.T(said.Cmd("apps", "open", n.name)))), looper.Pace{RetryAfter: appRetry}, n.comesInLine, looper.ChangeToWhatIts(n, &n.goal))
}

func (n *Dataset) Tend() {
	g := n.g
	g.tendInstalled(n)
	g.checks(n, wherever, looper.Does("check the dataset "+n.name).Shortly("check it").Within(looksWithin), n.checkFiles, everyMinute).outdatedWhile(n.isToBeLookedAt)
	looper.Actuator(n, looper.Does("tidy the dataset "+n.name).Shortly("tidy it").Within(looksWithin).Noting(fixedBy(said.T("let the app write there, and it's tried again by itself"))), looper.Pace{RetryAfter: tidiesAgain}, n.tidies, looper.ChangeTo(n))
	looper.Actuator(n, looper.Does("convert what's in the dataset "+n.name).Shortly("convert what's in it").Within(looksWithin+ConvertsWithin+time.Minute).Noting(fixedBy(n.convertFix())), looper.Pace{}, n.converts, looper.ChangeTo(n))
	g.judges(n, evaluating.Of3(n.readsItsFile(n), &n.files, g.hooksGoing(n), n.judged))
	g.describes(n, evaluating.Of3(n.status, n.file, &n.files, n.described))
}

func (n *remoteNode) Tend() {
	g := n.g
	g.stream(n, n.following(), n.follows(g.settings()))
	looper.Sensor(n, looper.Does("reach "+n.name).Shortly("reach it"), n.hear, n.following().Any())
	g.takesInItsFile(n)
	g.judges(n, evaluating.Of6(&n.definition, &n.unloaded, &n.taken, &n.state, g.theTime(), g.hooksGoing(n), n.judged))
}

func (n *providerNode) Tend() {
	g := n.g
	g.takesInItsFile(n)
	g.keepsStateFile(n, "provider "+n.name)
	n.tendsItself(g)
	n.set = looper.Evaluator(n, HowItsSet, evaluating.Of4(&n.definition, &n.unloaded, &n.taken, &n.paused, howAProviderIsSet))
	g.judges(n, evaluating.Of5(n.set, &n.reading, &n.served, &n.usage, g.hooksGoing(n), n.judged))
	n.row = looper.Evaluator(n, ItsRow, n.asRow())
	g.describes(n, evaluating.Fixed(DependencyFacts{}))
}

func (n *dataFolder) Tend() {
	g := n.g
	n.Keeps(n.untaken, "untaken")
	g.stream(n, watchingMyFiles, always(watchMyFiles(g.app.Layout)))
	g.looksEvery(n, wherever, looper.Does("read which version converted the data folder").Shortly("read which version converted it"), n.readConvertedBy, everyTick)
	looper.Actuator(n, looper.Does("stop, to start again once the data folder can be converted, or as the version that did").Shortly("stop, to start again converted"), looper.Pace{}, n.stopToStartAgain, looper.ChangeTo(n).OnlyWhile(evaluating.Of2(&n.newer, &n.canGoOn, func(newer *error, goes *bool) bool { return newer != nil || goes != nil })))
	g.checks(n, here, looper.Does("check the data folder"), n.readDataFolder, everyFiveMinutes)
	n.looker = looper.Sensor(n, looper.Does("look at which files are there"), n.lookAtFiles, everyFiveMinutes.OnlyWhile(evaluating.Of1(&n.converted, isKept)), watchingMyFiles.Any(), itsFiles.about(n), aCheck.about(g.theApp()))
	looper.Actuator(n, looper.Does("delete the state files of what's gone"), looper.Pace{RetryAfter: savingRetry}, n.deleteGoneStateFiles, looper.ChangeTo(&appNode{}))
	g.judges(n, evaluating.Of4(&n.newer, &n.converted, &n.reading, g.hooksGoing(n), dataFolderJudged))
}

func (g *graph) takesInItsFile(o definedByFile) {
	takesItIn(o, looper.Does("take in the file of "+calledByKey(o.Key())).Shortly(takeInIts), takeOwnFile(o), g.fileOf(o))
}

func (g *graph) keepsStateFile(o savedThing, called string) {
	looper.Actuator(o, looper.Does("keep the state file of "+called).Shortly("keep its state file"), looper.Pace{AtMostEvery: savingEvery, RetryAfter: savingRetry}, keepStateFile(o), looper.ChangeTo(o))
}

func (g *graph) tendInstalled(o needsTrust) {
	g.takesInItsFile(o)
	called := calledByKey(o.Key())
	g.keepsStateFile(o, called)
	looper.Actuator(o, looper.Does("delete the secrets of "+called+" once it's long gone").Shortly("delete its secrets once it's long gone"), looper.Pace{}, deleteSecretsOnceGone(o), aNewHour.OnlyWhile(evaluating.Of1(&o.installed().fileGone, isKept)))
	g.looksEvery(o, wherever, looper.Does("forget "+called+" once it's long gone").Shortly("forget it once it's long gone"), forgetOnceGone(o), everyHour.OnlyWhile(evaluating.Of1(&o.installed().fileGone, isKept)))
}

func (n *dataFolder) readDataFolder(_ context.Context, _ looper.Fired) (looper.Change[*dataFolder], error) {
	a := n.g.app
	read := folderReading{setAside: a.Layout.setAsideKept(), secrets: a.SecretsProblems()}
	return func(w looper.Write, n *dataFolder) error { return n.reading.Holds(w, read) }, nil
}

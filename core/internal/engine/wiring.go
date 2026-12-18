package engine

import "github.com/BorysSerbyn/autonomator/core/internal/userfiles"

func init() {
	Streams = &streamStore{place{name: "streams", noun: "stream", descFiles: func(r userfiles.Readers) []string { return r.StreamFiles }, dir: Layout.Streams, required: true}}
	Apps = &appStore{place{name: "apps", noun: "app", descFiles: func(r userfiles.Readers) []string { return r.AppFiles }, dir: Layout.Apps}}
	stores = []Store{Hooks, Streams, Apps}
	installedStores = []Store{Hooks, Streams}
	promptStore = Hooks
	listenersOf = (*App).listeners
	statusWriter = (*App).Changed
	sendChange = (*App).sendChange
	sendQuestion = (*App).sendQuestion
	questions = []question{&notesAsked{}, &followedAsked{}, &trustAsked{}, &runsAsked{}, &hooksAsked{}, &streamsAsked{}, &appsAsked{}, &pluginsAsked{}, &signInsAsked{}, &permissionsAsked{}, &setupAsked{}, &reviewAsked{}, &blockingAsked{}, &catchUpAsked{}, &gapsAsked{}, &spendAsked{}, &appOpenAsked{}, &pluginAppsAsked{}, &updateAsked{}}
	stateChanges = []StateChange{&ranRun{}, &ranEnded{}, &foundGaps{}, &dismissedGaps{}, &cameDue{}, &spendRead{}, &catchingUp{}, &trusted{}, &forgotten{},
		&notified{}, &acknowledged{}, &delivered{}, &notificationsPruned{}, &appClosed{}, &releaseRead{}, &wokeUp{}, &pausedPastRate{}}
	alwaysHeld = []func(g *graph){func(g *graph) { g.top() }, func(g *graph) { g.mcpConnection() }, (*graph).holdPermissions, (*graph).holdRemotes, (*graph).holdReactors}
	alwaysReached = []func(a *App) Dependencies{everySignIn}
	definedOnLoad = []func(g *graph){(*graph).defineAll, (*graph).countWaiting}
	notesChanged = []func(g *graph){(*graph).countWaiting}
	onLoad = []func(a *App){func(a *App) { _ = a.Layout.migrateOnce(a.Plugins.Secrets) }, func(a *App) { a.Plugins.OpenApps = a.openAppsOf }}
	forgetters = []forgetter{forgetInstall, forgetSettings, forgetTrust, forgetSecrets, forgetOwn}
}

package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/userfiles"
)

func init() {
	Streams = &streamStore{place{name: "streams", noun: "stream", descFiles: func(r userfiles.Readers) []string { return r.StreamFiles }, dir: Layout.Streams, required: true}}
	Apps = &appStore{place{name: "apps", noun: "app", descFiles: func(r userfiles.Readers) []string { return r.AppFiles }, dir: Layout.Apps}}
	stores = []Store{Hooks, Streams, Apps}
	installedStores = []Store{Hooks, Streams}
	promptStore = Hooks
	builtInStreams = []streams.Stream{appEvents}
	requests = []any{&notesAsked{}, &followedAsked{}, &runsAsked{}, &hooksAsked{}, &streamsAsked{}, &appsAsked{}, &pluginsAsked{}, &signInsAsked{}, &permissionsAsked{}, &setupAsked{}, &reviewAsked{}, &untrustedAsked{}, &dependentsAsked{}, &dismissedAsked{}, &catchUpAsked{}, &gapsAsked{}, &spendAsked{}, &updateAsked{},
		&ranRun{}, &ranEnded{}, &dismissedGaps{}, &backfilled{}, &cameDue{}, &catchingUp{}, &trusted{}, &forgotten{}, &notified{}, &delivered{}, &notificationsPruned{}, &appClosed{}, &appOpenFailed{}, &releaseRead{}, &wokeUp{}, &pausedPastRate{}, &remembered{}, &dismissedStreamError{},
		&stopAct{}, &catchUpAct{}, &permissionAct{}, &runAct{}, &appOpenAct{}, &pluginAppsAct{}, &pluginsCheckAct{}, &hooksCheckAct{}, &toolsAct{}, &acknowledgeAct{}, &usageAct{}}
	toolsByDaemon = askTools
	alwaysHeld = []func(g *graph){func(g *graph) { g.hold(&appNode{}) }, func(g *graph) { g.hold(newMCPConnection()) }, func(g *graph) { g.hold(newUpdating()) }, (*graph).holdPermissions, (*graph).holdSignIns, (*graph).holdPlugins, (*graph).holdRemotes, (*graph).holdReactors}
	onLoad = []func(a *App){func(a *App) { _ = a.Layout.migrateOnce(a.Plugins.Secrets, nil) }, func(a *App) { a.Plugins.OpenApps = a.openAppsOf }}
	whyNotEditable = Layout.migratedByNewer
	forgetters = []forgetter{forgetDependents, forgetInstall, forgetSettings, forgetTrust, forgetSecrets, forgetOwn}
}

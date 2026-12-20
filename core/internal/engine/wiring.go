package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/userfiles"
)

func init() {
	Streams = &streamStore{place{name: "streams", noun: "stream", descFiles: func(r userfiles.Readers) []string { return r.StreamFiles }, dir: Layout.Streams, required: true}}
	Apps = &appStore{place{name: "apps", noun: "app", descFiles: func(r userfiles.Readers) []string { return r.AppFiles }, dir: Layout.Apps}}
	stores = []Store{Hooks, Streams, Apps}
	installedStores = []Store{Hooks, Streams}
	promptStore = Hooks
	requests = []any{&notesAsked{}, &followedAsked{}, &runsAsked{}, &hooksAsked{}, &streamsAsked{}, &appsAsked{}, &pluginsAsked{}, &signInsAsked{}, &permissionsAsked{}, &setupAsked{}, &reviewAsked{}, &untrustedAsked{}, &dependentsAsked{}, &dismissedAsked{}, &catchUpAsked{}, &gapsAsked{}, &spendAsked{}, &updateAsked{},
		&ranRun{}, &ranEnded{}, &dismissedGaps{}, &cameDue{}, &catchingUp{}, &trusted{}, &forgotten{}, &notified{}, &delivered{}, &notificationsPruned{}, &appClosed{}, &appOpenFailed{}, &appRead{}, &releaseRead{}, &updateRead{}, &mcpEndpointRead{}, &acknowledged{}, &permissionRequested{}, &permissionAsked{}, &catchUpRequested{}, &wokeUp{}, &pausedPastRate{}, &dismissedStreamError{},
		&stopAct{}, &catchUpAct{}, &permissionAct{}, &runAct{}, &gapRun{}, &appOpenAct{}, &pluginAppsAct{}, &pluginsCheckAct{}, &hooksCheckAct{}, &toolsAct{}, &acknowledgeAct{}, &usageAct{}}
	toolsByDaemon = askTools
	runAutomation = (*automationAction).run
	alwaysHeld = []func(g *graph, d definitions){(*graph).holdOwn, (*graph).holdPermissions, (*graph).holdSignIns, (*graph).holdPlugins, (*graph).holdRemotes, (*graph).holdReporters, (*graph).holdSensors}
	onLoad = []func(a *App){func(a *App) { a.Plugins.Listed = a.plugins }, func(a *App) { _ = a.Layout.migrateOnce(a.Plugins.Secrets, nil) }, func(a *App) { a.Plugins.OpenApps = a.openAppsOf }}
	whyNotEditable = Layout.migratedByNewer
	forgetters = []forgetter{forgetDependents, forgetInstall, forgetSettings, forgetTrust, forgetSecrets, forgetOwn}
}

func (g *graph) holdOwn(definitions) {
	g.hold(&appNode{})
	g.holdInbox()
	for _, n := range []statustree.Node{&backendNode{}, &dataFolder{}, &stateFile{}, &configFile{}, &loginShell{}, &clockStream{}, &mcpEndpoint{}} {
		g.hold(n)
	}
	g.hold(&appUpdate{})
	g.hold(&runHistory{})
}

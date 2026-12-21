package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func init() {
	Streams = &streamStore{place{name: "streams", noun: "stream", descFiles: []string{streams.File}, dir: Layout.Streams, required: true}}
	Apps = &appStore{place{name: "apps", noun: "app", descFiles: []string{apps.File}, dir: Layout.Apps}}
	stores = []Store{Hooks, Streams, Apps}
	installedStores = []Store{Hooks, Streams}
	promptStore = Hooks
	requests = []any{&notesAsked{}, &followedAsked{}, &runsAsked{}, &hooksAsked{}, &streamsAsked{}, &appsAsked{}, &pluginsAsked{}, &signInsAsked{}, &permissionsAsked{}, &reviewAsked{}, &untrustedAsked{}, &dependentsAsked{}, &catchUpPlanned{}, &gapsAsked{}, &spendAsked{}, &updateAsked{},
		&dismissedGaps{}, &trusted{}, &forgotten{}, &notified{}, &delivered{}, &releaseRead{}, &acknowledged{}, &catchUpRequested{}, &dismissedStreamError{}, &settingChanged{}, &turnedOn{}, &remoteSet{}, &remoteRemoved{}, &deleted{},
		&stopAct{}, &catchUpAct{}, &permissionAct{}, &runAct{}, &appOpenAct{}, &pluginAppsAct{}, &pluginsCheckAct{}, &hooksCheckAct{}, &toolsAct{}, &acknowledgeAct{}, &usageAct{}, &setupAct{}, &defineAct{}, &pluginAddAct{}, &pluginRemoveAct{}, &templateInstallAct{}, &templatesOverrideAct{}, &templatesSkipAct{}}
	toolsByDaemon = askTools
	theAppsOwnTools = ownTools{notifyMe}
	alwaysHeld = []func(g *graph, d definitions){(*graph).holdOwn, (*graph).holdPermissions, (*graph).holdSignIns, (*graph).holdPlugins, (*graph).holdRemotes, (*graph).holdReporters, (*graph).holdComponents}
	onLoad = []func(a *App){func(a *App) { a.Plugins.Listed = a.plugins }, func(a *App) { _ = a.Layout.migrateOnce(a.Plugins.Secrets, nil) }, func(a *App) { a.Plugins.OpenApps = a.openAppsOf }, func(a *App) { a.Plugins.Writes = a.writesConfig }}
	forgetters = []forgetter{stoppedFirst, forgetDependents, forgetInstall, forgetSettings, forgetTrust, forgetSecrets, forgetOwn}
	keychainHolds = []func(g *graph) []keptSecret{pingsToKeep}
}

func (g *graph) holdOwn(definitions) {
	g.hold(&appNode{})
	g.holdInbox()
	for _, n := range []statustree.Node{&backendNode{}, &dataFolder{}, &stateFile{}, &configFile{}, &loginShell{}, &clockStream{}, &changeStream{}, &mcpEndpoint{}} {
		g.hold(n)
	}
	g.hold(&appUpdate{})
	g.hold(&keychain{})
}

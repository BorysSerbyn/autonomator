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
	for _, s := range stores {
		stateFolders = append(stateFolders, stateFolder{s.key(""), s.Name()})
	}
	promptStore = Hooks
	requests = []any{&notesAsked{}, &followedAsked{}, &configuredAsked{}, &signInsToStore{}, &settingsAsked{}, &memoriesAsked{}, &templatesListed{}, &templatePlanned{}, &templateUpdatesAsked{}, &exportAsked{}, &runsAsked{}, &hookAsked{}, &hooksListed{}, &streamAsked{}, &streamsListed{}, &appAsked{}, &appsListed{}, &pluginsAsked{}, &signInsAsked{}, &permissionsAsked{}, &reviewAsked{}, &untrustedAsked{}, &dependentsAsked{}, &catchUpPlanned{}, &gapsAsked{}, &spendAsked{}, &updateAsked{},
		&dismissedGaps{}, &trusted{}, &notified{}, &delivered{}, &releaseRead{}, &updateStarting{}, &acknowledged{}, &catchUpRequested{}, &dismissedStreamError{}, &settingChanged{}, &memoryAdded{}, &memoryRemoved{}, &memoryEdited{}, &memoriesReplaced{}, &turnedOn{}, &remoteSet{}, &remoteRemoved{}, &deleted{},
		&stopAct{}, &catchUpAct{}, &permissionAct{}, &runAct{}, &appOpenAct{}, &pluginsCheckAct{}, &hooksCheckAct{}, &toolsAct{}, &acknowledgeAct{}, &usageAct{}, &setupAct{}, &backendAct{}, &reachAct{}, &compactAct{}, &defineAct{}, &reviewAct{}, &pluginAddAct{}, &pluginRemoveAct{}, &templateInstallAct{}, &templatesOverrideAct{}, &templatesSkipAct{}}
	toolsByDaemon = askTools
	theAppsOwnTools = ownTools{notifyMe}
	alwaysHeld = []func(g *graph){(*graph).holdOwn, (*graph).holdPermissions, (*graph).holdSignIns, (*graph).holdRemotes, (*graph).holdReporters, (*graph).holdComponents}
	forgetters = []forgetter{stoppedFirst, forgetDependents, forgetSettings, forgetSecrets, forgetOwn}
	sections = []section{pluginsSection{}, remotesSection{}}
	keychainHolds = []func(g *graph) []keptSecret{pingsToKeep}
}

func (g *graph) holdOwn() {
	g.hold(&appNode{})
	g.hold(&notifyTool{})
	for _, n := range []statustree.Node{&backendNode{}, &dataFolder{}, &stateFile{}, &configFile{}, &loginShell{}, &clockStream{}, &mcpEndpoint{}} {
		g.hold(n)
	}
	g.hold(&appUpdate{})
	g.hold(&keychain{})
}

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
	for _, s := range stores {
		stateFolders = append(stateFolders, stateFolder{s.key(""), s.Name()})
	}
	promptStore = Hooks
	requests = []any{&notesAsked{}, &followedAsked{}, &configuredAsked{}, &signInsToStore{}, &settingsAsked{}, &settingAsked{}, &memoriesAsked{}, &templatesListed{}, &templatePlanned{}, &templateUpdatesAsked{}, &exportAsked{}, &runsAsked{}, &runsPageAsked{}, &runEntryAsked{}, &hookAsked{}, &hooksListed{}, &streamAsked{}, &streamsListed{}, &appAsked{}, &appsListed{}, &pluginsAsked{}, &signInsAsked{}, &permissionsAsked{}, &reviewAsked{}, &untrustedAsked{}, &dependentsAsked{}, &catchUpPlanned{}, &gapsAsked{}, &spendAsked{}, &updateAsked{},
		&dismissedGaps{}, &trusted{}, &notified{}, &delivered{}, &releaseRead{}, &updateStarting{}, &acknowledged{}, &catchUpRequested{}, &dismissedStreamError{}, &settingChanged{}, &memoryAdded{}, &memoryRemoved{}, &memoryEdited{}, &memoriesCompacted{}, &turnedOn{}, &remoteSet{}, &remoteRemoved{},
		&deleteAct{}, &stopAct{}, &catchUpAct{}, &permissionAct{}, &runAct{}, &appOpenAct{}, &pluginsCheckAct{}, &hooksCheckAct{}, &toolsAct{}, &acknowledgeAct{}, &usageAct{}, &setupAct{}, &backendAct{}, &reachAct{}, &compactAct{}, &defineAct{}, &reviewAct{}, &pluginAddAct{}, &pluginRemoveAct{}, &templateInstallAct{}, &templatesOverrideAct{}, &templatesSkipAct{}}
	toolsByDaemon = askTools
	theAppsOwnTools = ownTools{notifyMe}
	loops = tending{}
	alwaysHeld = []func(g *graph){(*graph).holdOwn, (*graph).holdPermissions, (*graph).holdSignIns, (*graph).holdReporters, (*graph).holdAnnouncements}
	whyNotDeletable = []func(*graph, Store, string) error{stoppedFirst, notInUse}
	sections = []section{pluginsSection{}, remotesSection{}}
}

func (g *graph) holdOwn() {
	g.hold(&appNode{})
	g.hold(&notifyTool{})
	for _, n := range []statustree.Node{&backendNode{}, &dataFolder{}, &configFile{}, &loginShell{}, &clockStream{}, &mcpEndpoint{}} {
		g.hold(n)
	}
	g.hold(&appUpdate{})
	g.hold(&pingAddresses{})
}

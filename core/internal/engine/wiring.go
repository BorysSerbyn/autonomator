package engine

import (
	"slices"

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
		&deleteAct{}, &stopAct{}, &catchUpAct{}, &permissionAct{}, &runAct{}, &appOpenAct{}, &pluginsCheckAct{}, &hooksCheckAct{}, &toolsAct{}, &acknowledgeAct{}, &usageAct{}, &setupAct{}, &backendAct{}, &reachAct{}, &compactAct{}, &defineAct{}, &reviewAct{}, &pluginAddAct{}, &pluginRemoveAct{}, &templateInstallAct{}, &templatesOverrideAct{}, &templatesSkipAct{},
		&secretsChanged{}, &statusLineChanged{}, &mcpRegistered{}, &updateEnded{}}
	toolsByDaemon = askTools
	followsFromTheConfig = []func(*configRead) []statustree.Node{pluginsIn, remotesIn}
	templateOf = shippedAs
	theAppsParts = (*graph).parts
	theAppsOwnTools = ownTools{notifyMe}
	whyNotDeletable = []func(*graph, Store, string) error{stoppedFirst, notInUse}
}

func (g *graph) parts() []statustree.Node {
	return slices.Concat(
		[]statustree.Node{&notifyTool{}, &backendNode{}, &dataFolder{}, &configFile{}, &loginShell{}, &clockStream{}, &mcpEndpoint{}, &appUpdate{}, &pingAddresses{}, &permissionSystem{}},
		g.reporters(), announcements(), g.savedThings())
}

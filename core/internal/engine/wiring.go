package engine

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
)

func init() {
	Streams = &streamStore{place{name: "streams", noun: "stream", descFiles: []string{streams.File}, dir: Layout.Streams, required: true, shared: true}}
	Apps = &appStore{place{name: "apps", noun: "app", descFiles: []string{apps.File}, dir: Layout.Apps, shared: true}}
	Plugins = &pluginStore{place{name: "plugins", noun: "plugin", descFiles: []string{plugins.File}, dir: Layout.Plugins}}
	stores = []Store{Hooks, Streams, Apps, Plugins}
	for _, s := range stores {
		fileStores = append(fileStores, s)
		stateFolders = append(stateFolders, stateFolder{s.key(""), s.Name()})
	}
	Remotes = &remoteStore{place{name: "remotes", noun: "remote", dir: Layout.Remotes}}
	fileStores = append(fileStores, Remotes)
	promptStore = Hooks.(templates.Form)
	templateForms = []templates.Form{promptStore, Streams.(templates.Form), Apps.(templates.Form)}
	requests = []any{&notesAsked{}, &followedAsked{}, &remotesListed{}, &configuredAsked{}, &pluginsToConnect{}, &signInsToStore{}, &settingsAsked{}, &settingAsked{}, &memoriesAsked{}, &templatesListed{}, &templatePlanned{}, &templateUpdatesAsked{}, &runsPageAsked{}, &runEntryAsked{}, &hookAsked{}, &hooksListed{}, &streamAsked{}, &streamsListed{}, &appAsked{}, &appsListed{}, &pluginsAsked{}, &signInsAsked{}, &permissionsAsked{}, &reviewAsked{}, &untrustedAsked{}, &dependentsAsked{}, &catchUpPlanned{}, &gapsAsked{}, &updateAsked{},
		&dismissedGaps{}, &trusted{}, &notified{}, &delivered{}, &releaseRead{}, &updateStarting{}, &acknowledged{}, &catchUpRequested{}, &dismissedStreamError{}, &settingChanged{}, &memoryAdded{}, &memoryRemoved{}, &memoryEdited{}, &memoriesCompacted{}, &turnedOn{}, &remoteSet{}, &remoteRemoved{},
		&deleteAct{}, &stopAct{}, &checkAct{}, &exportAct{}, &catchUpAct{}, &permissionAct{}, &runAct{}, &appOpenAct{}, &pluginsCheckAct{}, &hooksCheckAct{}, &servedAct{}, &acknowledgeAct{}, &usageAct{}, &setupAct{}, &backendAct{}, &reachAct{}, &compactAct{}, &defineAct{}, &reviewAct{}, &pluginAddAct{}, &templateInstallAct{}, &templatesOverrideAct{}, &templatesSkipAct{}}
	templateOf = shippedAs
	theAppsParts = (*graph).parts
	theAppsOwnTools = ownTools{notifyMe}
	whyNotDeletable = []func(*graph, Store, string) error{stoppedFirst, notInUse, withoutAccounts}
}

func (g *graph) parts() []statustree.Node {
	return slices.Concat(
		[]statustree.Node{&notifyTool{}, &backendNode{}, &dataFolder{}, &configFile{}, &loginShell{}, &clockStream{}, &mcpEndpoint{}, &appUpdate{}, &pingAddresses{}, &permissionSystem{}},
		g.reporters(), announcements(), g.savedThings())
}

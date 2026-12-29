package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/appevents"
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
	Providers = &providerStore{place{name: "providers", noun: "provider", dir: Layout.Providers}}
	fileStores = append(fileStores, Remotes, Providers)
	stateFolders = append(stateFolders, stateFolder{providerKey, Providers.Name()})
	promptStore = Hooks.(templates.Form)
	templateForms = []templates.Form{promptStore, Streams.(templates.Form), Apps.(templates.Form)}
	requests = []any{&notificationsAsked{}, &notificationAsked{}, &followedAsked{}, &remotesListed{}, &providersListed{}, &configuredAsked{}, &pluginsToConnect{}, &signInsToStore{}, &settingsAsked{}, &settingAsked{}, &memoriesAsked{}, &templatesListed{}, &templatePlanned{}, &templateUpdatesAsked{}, &runsPageAsked{}, &runEntryAsked{}, &hookAsked{}, &hooksListed{}, &streamAsked{}, &streamsListed{}, &appAsked{}, &appsListed{}, &pluginsAsked{}, &signInsAsked{}, &permissionsAsked{}, &reviewAsked{}, &untrustedAsked{}, &dependentsAsked{}, &catchUpPlanned{}, &gapsAsked{}, &updateAsked{},
		&dismissedGaps{}, &trusted{}, &notified{}, &delivered{}, &releaseRead{}, &updateStarting{}, &acknowledged{}, &catchUpRequested{}, &dismissedStreamError{}, &settingChanged{}, &memoryAdded{}, &memoryRemoved{}, &memoryEdited{}, &memoriesCompacted{}, &turnedOn{}, &remoteSet{}, &providerSet{},
		&deleteAct{}, &stopAct{}, &checkAct{}, &exportAct{}, &catchUpAct{}, &permissionAct{}, &runAct{}, &appOpenAct{}, &pluginsCheckAct{}, &hooksCheckAct{}, &servedAct{}, &acknowledgeAct{}, &usageAct{}, &setupAct{}, &backendAct{}, &reachAct{}, &compactAct{}, &defineAct{}, &reviewAct{}, &templateInstallAct{}, &templatesOverrideAct{}, &templatesSkipAct{}}
	templateOf = shippedAs
	for _, s := range fileStores {
		kindsOfThings = append(kindsOfThings, kindOfThing{s.key(""), func(name string) thing { return s.node(name) }})
	}
	kindsOfThings = append(kindsOfThings, kindOfThing{signInKey, func(name string) thing { return &SignIn{name: name} }}, kindOfThing{historyKey, func(name string) thing { return &runHistory{name: name, of: automationKey + name} }}, kindOfThing{permissionKey, func(name string) thing { return &Permission{id: name} }})
	aFileAsksForToo = map[string][]string{automationKey: {historyKey}}
	whatRefuses = partsOf(func() thing { return &dataFolder{} }, func() thing { return &clockStream{} })
	bootGraph = partsOf(
		func() thing { return &notifyTool{} }, func() thing { return &backendNode{} }, func() thing { return &dataFolder{} }, func() thing { return &configFile{} }, func() thing { return &loginShell{} }, func() thing { return &clockStream{} }, func() thing { return &mcpEndpoint{} }, func() thing { return &appUpdate{} }, func() thing { return &pingAddresses{} }, func() thing { return &permissionSystem{} },
		func() thing {
			return &appStream{name: appevents.Stream.Name, lines: func(g *graph) source { return always(g.appEventLines) }}
		},
		func() thing { return &appStream{name: whatsAskedFor} })
	theAppsOwnTools = ownTools{notifyMe}
	whyNotDeletable = []func(definedByFile) error{stoppedFirst}
}

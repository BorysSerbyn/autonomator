package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/datasets"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/appevents"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func init() {
	Streams = &streamStore{place{name: "streams", noun: "stream", descFiles: []string{streams.File}, dir: Layout.Streams, required: true, shared: true, beforeRecords: true}}
	Apps = &appStore{place{name: "apps", noun: "app", descFiles: []string{apps.File}, dir: Layout.Apps, shared: true, listedAlone: true, beforeRecords: true}}
	Plugins = &pluginStore{place{name: "plugins", noun: "plugin", descFiles: []string{plugins.File}, dir: Layout.Plugins, listedAlone: true}}
	Datasets = &datasetStore{place{name: "datasets", noun: "dataset", descFiles: []string{datasets.File}, dir: Layout.Datasets, required: true}}
	stores = []Store{Hooks, Streams, Apps, Plugins, Datasets}
	for _, s := range stores {
		fileStores = append(fileStores, s)
		kindsOfThings = append(kindsOfThings, kindOfThing{prefix: s.key(""), named: func(name string) thing { return s.node(name) }, state: s.Name()})
	}
	Remotes = &remoteStore{place{name: "remotes", noun: "remote", dir: Layout.Remotes}}
	Providers = &providerStore{place{name: "providers", noun: "provider", dir: Layout.Providers}}
	fileStores = append(fileStores, Remotes, Providers)
	promptStore = formOf(Hooks)
	for _, s := range stores {
		templateForms = append(templateForms, formOf(s))
	}
	requests = []any{&notificationsAsked{}, &notificationAsked{}, &followedAsked{}, &remotesListed{}, &providersListed{}, &configuredAsked{}, &pluginsToConnect{}, &signInsToStore{}, &settingsAsked{}, &settingAsked{}, &memoriesAsked{}, &templatesListed{}, &pagesListed{}, &templatePlanned{}, &templateUpdatesAsked{}, &runsPageAsked{}, &runEntryAsked{}, &hookAsked{}, &hooksListed{}, &streamAsked{}, &streamsListed{}, &appAsked{}, &appsListed{}, &datasetAsked{}, &datasetsListed{}, &datasetFilesListed{}, &datasetFileRead{}, &pluginsAsked{}, &signInsAsked{}, &permissionsAsked{}, &reviewAsked{}, &untrustedAsked{}, &dependentsAsked{}, &catchUpPlanned{}, &gapsAsked{}, &updateAsked{},
		&dismissedGaps{}, &trusted{}, &notified{}, &delivered{}, &releaseRead{}, &statusLineSaw{}, &updateStarting{}, &acknowledged{}, &catchUpRequested{}, &dismissedStreamError{}, &settingChanged{}, &llmProviderListed{}, &memoryAdded{}, &memoryRemoved{}, &memoryEdited{}, &memoriesCompacted{}, &turnedOn{}, &remoteSet{}, &providerSet{},
		&deleteAct{}, &stopAct{}, &checkAct{}, &exportAct{}, &catchUpAct{}, &permissionAct{}, &runAct{}, &appOpenAct{}, &datasetWriteAct{}, &datasetDeleteAct{}, &providersCheckAct{}, &providerOffersAct{}, &serverTryAct{}, &pluginsCheckAct{}, &hooksCheckAct{}, &servedAct{}, &acknowledgeAct{}, &usageAct{}, &setupAct{}, &reachAct{}, &compactAct{}, &defineAct{}, &reviewAct{}, &templateInstallAct{}, &pageInstallAct{}, &pageUninstallAct{}, &templatesOverrideAct{}, &templatesSkipAct{}}
	templateOf = (*graph).shippedAs
	kindsOfThings = append(kindsOfThings, kindOfThing{prefix: remoteKey, named: func(name string) thing { return Remotes.node(name) }}, kindOfThing{prefix: providerKey, named: func(name string) thing { return Providers.node(name) }, state: Providers.Name()}, kindOfThing{prefix: signInKey, named: func(name string) thing { return &SignIn{name: name} }}, kindOfThing{prefix: permissionKey, named: func(name string) thing { return &Permission{id: name} }},
		kindOfThing{prefix: historyKey, named: func(name string) thing { return &runHistory{name: name, of: automationKey + name} }, comesTo: automationKey, folder: Layout.History},
		kindOfThing{prefix: toDoKey, named: func(name string) thing { return &toDoList{name: name} }, comesTo: automationKey, folder: Layout.ToDos, state: "to-do"})
	for _, k := range kindsOfThings {
		if k.state != "" {
			stateFolders = append(stateFolders, stateFolder{k.prefix, k.state})
		}
	}
	whatRefuses = partsOf(func() thing { return &dataFolder{} }, func() thing { return &clockStream{} })
	bootGraph = partsOf(
		func() thing { return &notifyTool{} }, func() thing { return &spending{} }, func() thing { return &dataFolder{} }, func() thing { return &configFile{} }, func() thing { return &loginShell{} }, func() thing { return &clockStream{} }, func() thing { return &mcpEndpoint{} }, func() thing { return &appUpdate{} }, func() thing { return &pingAddresses{} }, func() thing { return &permissionSystem{} },
		func() thing {
			return &appStream{name: appevents.Stream.Name, lines: func(g *graph) source { return always(g.appEventLines) }}
		},
		func() thing { return &appStream{name: whatsAskedFor} })
	theAppsOwnTools = ownTools{notifyMe}
	whyNotDeletable = []func(definedByFile) error{stoppedFirst}
}

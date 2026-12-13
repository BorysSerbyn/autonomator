package engine

import "time"

func init() {
	Streams = &streamStore{place{name: "streams", noun: "stream", descFiles: streamDescFiles, dir: Layout.Streams, required: true}}
	Apps = &appStore{place{name: "apps", noun: "app", descFiles: appDescFiles, dir: Layout.Apps}}
	stores = []Store{Hooks, Streams, Apps}
	installedStores = []Store{Hooks, Streams}
	promptStore = Hooks
	listenersOf = (*App).listeners
	afterRuns = []afterRun{
		syncGaps,
		func(a *App, _ *Hook, _ *RunConfig) { notifyTurnedRed(a, time.Now()) },
	}
	onLoad = []func(a *App){func(a *App) { _ = a.Layout.migrateOnce(a.Plugins.Secrets) }, func(a *App) { a.Plugins.OpenApps = a.openAppsOf }}
	forgetters = []forgetter{forgetInstall, forgetSettings, forgetTrust, forgetSecrets, forgetOwn}
}

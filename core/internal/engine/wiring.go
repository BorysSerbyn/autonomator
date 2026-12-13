package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
)

func init() {
	Streams = &streamStore{place{name: "streams", noun: "stream", descFiles: streamDescFiles, dir: Layout.Streams, required: true}}
	Apps = &appStore{place{name: "apps", noun: "app", descFiles: appDescFiles, dir: Layout.Apps}}
	stores = []Store{Clocked, Hooks, Streams, Apps}
	installedStores = []Store{Clocked, Hooks, Streams}
	promptStore = Clocked
	storeOfHook = func(h hooks.Hook) Store { return storeFor(h) }
	storeOfName = func(l Layout, name string) Store { return storeNamed(l, name) }
	automationFiles = Clocked.Files
	sectionOf = func(l Layout, name string) string { return storeNamed(l, name).shown.Section }
	afterRuns = []afterRun{
		syncGaps,
		func(a *App, _ *Hook, _ *RunConfig) { notifyTurnedRed(a, time.Now()) },
	}
	onLoad = []func(a *App){func(a *App) { _ = a.Layout.migrateOnce(a.Plugins.Secrets) }, func(a *App) { a.Plugins.OpenApps = a.openAppsOf }}
	forgetters = []forgetter{forgetInstall, forgetSettings, forgetTrust, forgetSecrets, forgetOwn}
}

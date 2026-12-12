package engine

import "time"

func init() {
	Routines = &routineStore{place{name: "routines", noun: "routine", descFiles: routineFiles, dir: Layout.Routines}}
	Streams = &streamStore{place{name: "streams", noun: "stream", descFiles: streamFiles, dir: Layout.Streams, required: true}}
	Apps = &appStore{place{name: "apps", noun: "app", descFiles: appFiles, dir: Layout.Apps}}
	stores = []Store{Routines, Streams, Apps}
	afterRuns = []afterRun{
		syncGaps,
		func(a *App, _ *Routine, _ *RunConfig) { notifyTurnedRed(a, time.Now()) },
	}
	onLoad = []func(a *App){func(a *App) { _ = a.Layout.migrate(a.Plugins.Secrets) }, func(a *App) { a.Plugins.OpenApps = a.openAppsOf }}
	forgetters = []forgetter{forgetInstall, forgetSettings, forgetTrust, forgetSecrets, forgetOwn}
}

package engine

import "time"

func init() {
	afterRuns = []afterRun{
		syncGaps,
		func(a *App, _ *Hook, _ *RunConfig) { notifyTurnedRed(a, time.Now()) },
	}
	onLoad = []func(a *App){func(a *App) { _ = a.Layout.migrate(a.Plugins.Secrets) }, func(a *App) { a.Plugins.OpenApps = a.openAppsOf }}
	forgetters = []forgetter{forgetInstall, forgetSettings, forgetTrust, forgetSecrets, forgetMemories, forgetHolds}
}

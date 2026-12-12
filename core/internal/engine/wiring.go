package engine

import "time"

func init() {
	afterRuns = []afterRun{
		syncGaps,
		func(a *App, _ *Hook, _ *RunConfig) { notifyTurnedRed(a, time.Now()) },
	}
	onLoad = []func(a *App){func(a *App) { a.Plugins.OpenApps = a.openAppsOf },
		func(a *App) { _ = a.replaceAppProcesses() }}
	forgetters = []forgetter{forgetInstall, forgetSettings, forgetTrust, forgetSecrets, forgetMemories, forgetHolds}
}

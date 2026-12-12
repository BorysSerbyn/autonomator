package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
)

func init() {
	Routines = &hookStore{place: place{name: "routines", noun: "routine", descFiles: []string{hooks.RoutineFile, hooks.ProgramFile}, dir: Layout.Routines},
		programFile: hooks.RoutineFile, dataDir: "program-data", secret: "program"}
	Hooks = &hookStore{place: place{name: "hooks", noun: "hook", descFiles: []string{hooks.HookFile, hooks.HookPrompt}, dir: Layout.Hooks},
		programFile: hooks.HookFile, onEvents: true, dataDir: "hook-data", secret: "hook"}
	Streams = &streamStore{place{name: "streams", noun: "stream", descFiles: streamFiles, dir: Layout.Streams, required: true}}
	Apps = &appStore{place{name: "apps", noun: "app", descFiles: appFiles, dir: Layout.Apps}}
	stores = []Store{Routines, Hooks, Streams, Apps}
	afterRuns = []afterRun{
		syncGaps,
		func(a *App, _ *Hook, _ *RunConfig) { notifyTurnedRed(a, time.Now()) },
	}
	onLoad = []func(a *App){func(a *App) { _ = a.Layout.migrateOnce(a.Plugins.Secrets) }, func(a *App) { a.Plugins.OpenApps = a.openAppsOf }}
	forgetters = []forgetter{forgetInstall, forgetSettings, forgetTrust, forgetSecrets, forgetOwn}
}

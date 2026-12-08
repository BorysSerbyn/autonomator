package engine

import (
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/watchers"
)

// Layout is where the app keeps its files: all of them in the data folder,
// which is the config file's folder. `paths` shows the ones frontends use.
type Layout struct{ config string }

// LayoutOf is the layout of the data folder holding the config file at path.
func LayoutOf(configPath string) Layout { return Layout{config: configPath} }

// Config is the config file.
func (l Layout) Config() string { return l.config }

// Data is the data folder.
func (l Layout) Data() string { return filepath.Dir(l.config) }

func (l Layout) in(elem ...string) string {
	return filepath.Join(append([]string{l.Data()}, elem...)...)
}

// Routines is the routines folder.
func (l Layout) Routines() string { return routines.Dir(l.Data()) }

// Programs is the programs folder: the app's copies of the programs added.
func (l Layout) Programs() string { return programs.Dir(l.Data()) }

// ProgramData is a program's own folder, where its runs work.
func (l Layout) ProgramData(program string) string { return l.in("program-data", program) }

// Hooks is the hooks folder: the app's copies of the hooks added.
func (l Layout) Hooks() string { return hooks.Dir(l.Data()) }

// HookData is a program hook's own folder, where its runs work.
func (l Layout) HookData(hook string) string { return l.in("hook-data", hook) }

// Watchers is the watchers folder: the app's copies of the watchers added.
func (l Layout) Watchers() string { return watchers.Dir(l.Data()) }

// WatcherData is a watcher's own folder, where it runs.
func (l Layout) WatcherData(watcher string) string { return l.in("watcher-data", watcher) }

// WatcherState is what the daemon keeps of each watcher: its cursor and the
// events it has seen.
func (l Layout) WatcherState() string { return l.in("watcher-state.json") }

// RunStatus is the run-status file frontends watch.
func (l Layout) RunStatus() string { return l.in("run-status.json") }

// Red is what was red when the core last looked, to notify only what turns red.
func (l Layout) Red() string { return l.in("red.json") }

// Notifications is the notifications file frontends deliver from.
func (l Layout) Notifications() string { return l.in("notifications.json") }

// History is the run history's folder.
func (l Layout) History() string { return l.in("history") }

// MCPChanges logs every side-effecting call made through `mcp serve`.
func (l Layout) MCPChanges() string { return l.in("mcp-changes.jsonl") }

// Memories is the memories folder.
func (l Layout) Memories() string { return l.in("memories") }

func (l Layout) secretsFile() string { return l.in("secrets.json") }

// Trust records which routines are trusted with what.
func (l Layout) Trust() string { return l.in("trust.json") }

// Plugins holds the plugin folders `plugins add --dir` installed.
func (l Layout) Plugins() string { return l.in("plugins") }

// PluginData is an in-process plugin's own folder.
func (l Layout) PluginData(plugin string) string { return l.in("plugin-data", plugin) }

// SessionFolder is where a routine that saves its sessions but sets no
// folder works: its own, kept, so the sessions can be resumed from it.
func (l Layout) SessionFolder(routine string) string { return l.in("session-folders", routine) }

// SchedulerState records which occurrences the scheduler handled.
func (l Layout) SchedulerState() string { return l.in("scheduler-state.json") }

// PlanUsage is what's known of the Claude plan's usage (claude-code).
func (l Layout) PlanUsage() string { return l.in("plan-usage.json") }

// StatusLine is my Claude Code status line as it was before the app wrapped
// it (to run it, and to put it back).
func (l Layout) StatusLine() string { return l.in("statusline.json") }

// CLIVersions keeps the installed agent CLIs' versions, by binary (agent.InstalledVersion).
func (l Layout) CLIVersions() string { return l.in("cli-versions.json") }

// LoginPath caches the login shell's PATH.
func (l Layout) LoginPath() string { return l.in("login-path") }

// Reports holds run reports written for opening.
func (l Layout) Reports() string { return l.in("reports") }

// RemoteCache is what the scheduler keeps of a remote's latest state.
func (l Layout) RemoteCache(name string) string { return l.in("remotes", name+".json") }

// RemoteNotifications is the scheduler's snapshot of a window of a remote's notifications.
func (l Layout) RemoteNotifications(name string) string {
	return l.in("remotes", name+".notifications.json")
}

// RemoteShown is the time up to which a remote's notifications were offered to my frontends.
func (l Layout) RemoteShown(name string) string { return l.in("remotes", name+".shown.json") }

// StartLog is where runs started with `start` log.
func (l Layout) StartLog() string { return l.in("start.log") }

// FrontendLog is the log the frontends keep, if they keep one (the Linux
// tray: why a window didn't open, what failed starting).
func (l Layout) FrontendLog() string { return l.in("frontend.log") }

// UpdateLog is where a detached update logs.
func (l Layout) UpdateLog() string { return l.in("update.log") }

// UpdateProgress is how the latest update went, or is going.
func (l Layout) UpdateProgress() string { return l.in("update-progress.json") }

// StopRequests holds the stop requests `stop` writes, one file per routine.
func (l Layout) StopRequests() string { return l.in("stop") }

// StopRequest is the file `stop` writes to stop a routine's run, whichever
// process runs it.
func (l Layout) StopRequest(routine string) string { return filepath.Join(l.StopRequests(), routine) }

// Locks holds the per-credential OAuth refresh locks, each routine's lock
// and the update lock.
func (l Layout) Locks() string { return l.in("locks") }

// RoutineLock is held by a routine's run (a routine never overlaps itself).
func (l Layout) RoutineLock(routine string) string {
	return filepath.Join(l.Locks(), "routine-"+routine+".lock")
}

// Dismissed is the file of a routine's (or a hook's) occurrences I dismissed.
func (l Layout) Dismissed(name string) string { return filepath.Join(l.in("dismissed"), name+".json") }

// Backfilled is the file of a routine's backfilled occurrences.
func (l Layout) Backfilled(name string) string {
	return filepath.Join(l.in("backfilled"), name+".json")
}

// CatchUpStop is the file `stop` writes to stop a routine's (or a hook's)
// catch-up.
func (l Layout) CatchUpStop(name string) string {
	return filepath.Join(l.Locks(), "catch-up-"+name+".stop")
}

// CatchUpLock is held by a routine's (or a hook's) catch-up while it runs.
func (l Layout) CatchUpLock(name string) string {
	return filepath.Join(l.Locks(), "catch-up-"+name+".lock")
}

// UpdateAuto is what automatic updates keep between the scheduler's passes.
func (l Layout) UpdateAuto() string { return l.in("update-auto.json") }

// ReleaseNotes keeps releases' notes read from GitHub, one file each.
func (l Layout) ReleaseNotes() string { return l.in("release-notes") }

// UpdateLock is held while an update installs.
func (l Layout) UpdateLock() string { return filepath.Join(l.Locks(), "update.lock") }

// RunQueueLock is the device-wide run queue.
func (l Layout) RunQueueLock() string { return l.in("run.lock") }

// EditLock serializes changes to routines and plugins.
func (l Layout) EditLock() string { return l.in("edit.lock") }

// Permissions is what the scheduler last found of the permissions things
// declare (permissions.json).
func (l Layout) Permissions() string { return l.in("permissions.json") }

// TemplateInstalls records what was installed from a template (installs).
func (l Layout) TemplateInstalls() string { return l.in("template-installs.json") }

// PermissionRequests holds requests to ask the OS for a permission, which
// the scheduler takes (a file per permission).
func (l Layout) PermissionRequests() string { return l.in("permission-requests") }

// DaemonLock is held by the one running daemon.
func (l Layout) DaemonLock() string { return l.in("daemon.lock") }

// SSHAgentProblem is what keeps the scheduler's ssh from the SSH agent, when something does.
func (l Layout) SSHAgentProblem() string { return l.in("ssh-agent-problem") }

// WakeRequest is the file a command that changed what the scheduler runs
// writes, for it to make a pass at once (Wake).
func (l Layout) WakeRequest() string { return l.in("wake") }

package engine

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type Layout struct{ config string }

func LayoutOf(configPath string) Layout { return Layout{config: configPath} }

func (l Layout) Config() string { return l.config }

func (l Layout) Data() string { return filepath.Dir(l.config) }

func (l Layout) in(elem ...string) string {
	return filepath.Join(append([]string{l.Data()}, elem...)...)
}

func (l Layout) Routines() string { return routines.Dir(l.Data()) }

func (l Layout) Programs() string { return programs.Dir(l.Data()) }

func (l Layout) ProgramData(program string) string { return l.in("program-data", program) }

func (l Layout) Hooks() string { return hooks.Dir(l.Data()) }

func (l Layout) HookData(hook string) string { return l.in("hook-data", hook) }

func (l Layout) Streams() string { return streams.Dir(l.Data()) }

func (l Layout) StreamData(stream string) string { return l.in("stream-data", stream) }

func (l Layout) Apps() string { return apps.Dir(l.Data()) }

func (l Layout) StreamState() string { return l.in("stream-state.json") }

func (l Layout) formerPaths() [][2]string {
	return [][2]string{
		{streams.FormerDir(l.Data()), l.Streams()},
		{l.in("watcher-data"), l.in("stream-data")},
		{l.in("watcher-state.json"), l.StreamState()},
	}
}

func (l Layout) MoveFormerPaths() error {
	var errs []error
	for _, p := range l.formerPaths() {
		errs = append(errs, move(p[0], p[1]))
	}
	return errors.Join(errs...)
}

type LeftOver struct{ Former, Kept string }

func (l Layout) FormerPathsLeft() []LeftOver {
	var left []LeftOver
	for _, p := range l.formerPaths() {
		entries, err := os.ReadDir(p[0])
		switch {
		case err == nil:
			for _, e := range entries {
				left = append(left, LeftOver{filepath.Join(p[0], e.Name()), filepath.Join(p[1], e.Name())})
			}
		case exists(p[0]):
			left = append(left, LeftOver{p[0], p[1]})
		}
	}
	return left
}

func move(from, to string) error {
	info, err := os.Lstat(from)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	kept, err := os.Lstat(to)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return os.Rename(from, to)
	case err != nil:
		return err
	case !info.IsDir():
		if info.ModTime().After(kept.ModTime()) {
			return os.Rename(from, to)
		}
		return nil
	}
	entries, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if src, dst := filepath.Join(from, e.Name()), filepath.Join(to, e.Name()); !exists(dst) {
			if err := os.Rename(src, dst); err != nil {
				return err
			}
		}
	}
	_ = os.Remove(from)
	return nil
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func (l Layout) RunStatus() string { return l.in("run-status.json") }

func (l Layout) Red() string { return l.in("red.json") }

func (l Layout) Notifications() string { return l.in("notifications.json") }

func (l Layout) History() string { return l.in("history") }

func (l Layout) MCPChanges() string { return l.in("mcp-changes.jsonl") }

func (l Layout) Memories() string { return l.in("memories") }

func (l Layout) secretsFile() string { return l.in("secrets.json") }

func (l Layout) Trust() string { return l.in("trust.json") }

func (l Layout) Plugins() string { return l.in("plugins") }

func (l Layout) PluginData(plugin string) string { return l.in("plugin-data", plugin) }

func (l Layout) SessionFolder(routine string) string { return l.in("session-folders", routine) }

func (l Layout) SchedulerState() string { return l.in("scheduler-state.json") }

func (l Layout) PlanUsage() string { return l.in("plan-usage.json") }

func (l Layout) StatusLine() string { return l.in("statusline.json") }

func (l Layout) CLIVersions() string { return l.in("cli-versions.json") }

func (l Layout) LoginPath() string { return l.in("login-path") }

func (l Layout) Reports() string { return l.in("reports") }

func (l Layout) RemoteCache(name string) string { return l.in("remotes", name+".json") }

func (l Layout) RemoteNotifications(name string) string {
	return l.in("remotes", name+".notifications.json")
}

func (l Layout) RemoteShown(name string) string { return l.in("remotes", name+".shown.json") }

func (l Layout) StartLog() string { return l.in("start.log") }

func (l Layout) FrontendLog() string { return l.in("frontend.log") }

func (l Layout) UpdateLog() string { return l.in("update.log") }

func (l Layout) UpdateProgress() string { return l.in("update-progress.json") }

func (l Layout) StopRequests() string { return l.in("stop") }

func (l Layout) StopRequest(routine string) string { return filepath.Join(l.StopRequests(), routine) }

func (l Layout) Locks() string { return l.in("locks") }

func (l Layout) RoutineLock(routine string) string {
	return filepath.Join(l.Locks(), "routine-"+routine+".lock")
}

func (l Layout) Dismissed(name string) string { return filepath.Join(l.in("dismissed"), name+".json") }

func (l Layout) Backfilled(name string) string {
	return filepath.Join(l.in("backfilled"), name+".json")
}

func (l Layout) CatchUpStop(name string) string {
	return filepath.Join(l.Locks(), "catch-up-"+name+".stop")
}

func (l Layout) CatchUpLock(name string) string {
	return filepath.Join(l.Locks(), "catch-up-"+name+".lock")
}

func (l Layout) UpdateAuto() string { return l.in("update-auto.json") }

func (l Layout) ReleaseNotes() string { return l.in("release-notes") }

func (l Layout) UpdateLock() string { return filepath.Join(l.Locks(), "update.lock") }

func (l Layout) RunQueueLock() string { return l.in("run.lock") }

func (l Layout) EditLock() string { return l.in("edit.lock") }

func (l Layout) Permissions() string { return l.in("permissions.json") }

func (l Layout) Unmet() string { return l.in("unmet.json") }

func (l Layout) TemplateInstalls() string { return l.in("template-installs.json") }

func (l Layout) PermissionRequests() string { return l.in("permission-requests") }

func (l Layout) DaemonLock() string { return l.in("daemon.lock") }

func (l Layout) SSHAgentProblem() string { return l.in("ssh-agent-problem") }

func (l Layout) WakeRequest() string { return l.in("wake") }

package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type Layout struct{ config string }

func LayoutOf(configPath string) Layout { return Layout{config: configPath} }

func (l Layout) Config() string { return l.config }

func (l Layout) Data() string { return filepath.Dir(l.config) }

func (l Layout) in(elem ...string) string {
	return filepath.Join(append([]string{l.Data()}, elem...)...)
}

func (l Layout) Streams() string { return streams.Dir(l.Data()) }

func (l Layout) StreamData(stream string) string { return l.in("stream-data", stream) }

func (l Layout) Apps() string { return apps.Dir(l.Data()) }

func (l Layout) StreamState() string { return l.in("stream-state.json") }

func (l Layout) RunStatus() string { return l.in("run-status.json") }
func (l Layout) RunFacts() string  { return l.in("run-facts.json") }

func (l Layout) Statuses() string { return l.in("statuses.json") }

func (l Layout) Notifications() string { return l.in("notifications.json") }

func (l Layout) History() string { return l.in("history") }

func (l Layout) MCPChanges() string { return l.in("mcp-changes.jsonl") }

func (l Layout) Memories() string { return l.in("memories") }

func (l Layout) secretsFile() string { return l.in("secrets.json") }

func (l Layout) Trust() string { return l.in("trust.json") }

func (l Layout) Plugins() string { return l.in("plugins") }

func (l Layout) PluginData(plugin string) string { return l.in("plugin-data", plugin) }

func (l Layout) SessionFolder(hook string) string { return l.in("session-folders", hook) }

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

func (l Layout) StartLog() string { return l.in("start.log") }

func (l Layout) FrontendLog() string { return l.in("frontend.log") }

func (l Layout) UpdateLog() string { return l.in("update.log") }

func (l Layout) UpdateProgress() string { return l.in("update-progress.json") }

func (l Layout) StopRequests() string { return l.in("stop") }

func (l Layout) StopRequest(hook string) string { return filepath.Join(l.StopRequests(), hook) }

func (l Layout) Locks() string { return l.in("locks") }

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

func (l Layout) DaemonSocket() string {
	path := l.in("daemon.sock")
	if len(path) <= socketPathMax {
		return path
	}
	sum := sha256.Sum256([]byte(path))
	return filepath.Join(os.TempDir(), product.Command+"-"+hex.EncodeToString(sum[:6])+".sock")
}

const socketPathMax = 100

func (a *App) CatchingUp(name string) bool {
	if _, err := os.Stat(a.Layout.CatchUpLock(name)); err != nil {
		return false
	}
	unlock, err := filelock.Lock(a.Layout.CatchUpLock(name), false)
	if err != nil {
		return errors.Is(err, filelock.ErrHeld)
	}
	unlock()
	return false
}

func (a *App) RunFacts() (*runstatus.Facts, error) { return runstatus.LoadFacts(a.Layout.RunFacts()) }

var statusWriter func(a *App) error

func (a *App) statusChanged() error {
	if a.passNow != nil {
		a.passNow()
		return nil
	}
	return statusWriter(a)
}

package engine

import (
	"path/filepath"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type Layout struct{ config string }

func LayoutOf(configPath string) Layout { return Layout{config: configPath} }

func (l Layout) Config() string { return l.config }

func (l Layout) absolute() string {
	if path, err := filepath.Abs(l.config); err == nil {
		return path
	}
	return l.config
}

func (l Layout) AtUsualPath() bool {
	def, err := config.DefaultPath()
	return err == nil && def == l.absolute()
}

func (l Layout) Data() string { return filepath.Dir(l.config) }

func (l Layout) in(elem ...string) string {
	return filepath.Join(append([]string{l.Data()}, elem...)...)
}

func (l Layout) Streams() string { return streams.Dir(l.Data()) }

func (l Layout) StreamData(stream string) string { return l.in("stream-data", stream) }

func (l Layout) ProgramData(name string) string { return l.in("program-data", name) }

func (l Layout) Apps() string { return apps.Dir(l.Data()) }

func (l Layout) StreamState() string { return l.in("stream-state.json") }

func (l Layout) StreamLog(stream string) string { return l.in("seen", stream) }

func (l Layout) RunStatus() string { return l.in("run-status.json") }
func (l Layout) RunFacts() string  { return l.in("run-facts.json") }

func (l Layout) Statuses() string { return l.in("statuses.json") }

func (l Layout) State() string { return l.in("state") }

type stateFolder struct{ key, folder string }

var stateFolders []stateFolder

func (l Layout) StateOf(key string) string {
	for _, f := range stateFolders {
		if name, ok := strings.CutPrefix(key, f.key); ok {
			return filepath.Join(l.State(), f.folder, name+".json")
		}
	}
	return ""
}

func (l Layout) called(path string) string {
	rel, err := filepath.Rel(l.Data(), path)
	if err != nil {
		return path
	}
	return filepath.ToSlash(rel)
}

func (l Layout) Notifications() string { return l.in("notifications.json") }

func (l Layout) History() string { return l.in("history") }
func (l Layout) Spent() string   { return l.in("spent") }

func (l Layout) Gaps(hook string) string { return l.in("gaps", hook) }

func (l Layout) Notices() string { return l.in("notifications") }

func (l Layout) MCPChanges() string { return l.in("mcp-changes.jsonl") }

func (l Layout) MCPEndpoint() string { return l.in("mcp.json") }

func (l Layout) secretsFile() string { return l.in("secrets.json") }

func (l Layout) Trust() string { return l.in("trust.json") }

func (l Layout) Plugins() string { return l.in("plugins") }

func (l Layout) SessionFolder(hook string) string { return l.in("session-folders", hook) }

func (l Layout) PlanUsage() string { return l.in("plan-usage.json") }

func (l Layout) StatusLine() string { return l.in("statusline.json") }

func (l Layout) CLIVersions() string { return l.in("cli-versions.json") }

func (l Layout) LoginPath() string { return l.in("login-path") }

func (l Layout) Reports() string { return l.in("reports") }

func (l Layout) RemoteCache(name string) string { return l.in("remotes", name+".json") }

func (l Layout) RemoteNotifications(name string) string {
	return l.in("remotes", name+".notifications.json")
}

func (l Layout) FrontendLog() string { return l.in("frontend.log") }

func (l Layout) UpdateLog() string { return l.in("update.log") }

func (l Layout) UpdateProgress() string { return l.in("update-progress.json") }

func (l Layout) Locks() string { return l.in("locks") }

func (l Layout) ReleaseNotes() string { return l.in("release-notes") }

func (l Layout) UpdateLock() string { return filepath.Join(l.Locks(), "update.lock") }

func (l Layout) Unmet() string { return l.in("unmet.json") }

func (l Layout) DaemonLock() string { return l.in("daemon.lock") }

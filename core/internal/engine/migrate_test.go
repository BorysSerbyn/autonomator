//go:build unix

package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/installs"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

func (a *App) asIfEarlier(t *testing.T) *App {
	t.Helper()
	if err := os.Remove(a.Layout.Migrated()); err != nil {
		t.Fatal(err)
	}
	return a.reloaded(t)
}

func TestPromptsFromEarlierVersionsSpeakTheCurrentKeys(t *testing.T) {
	a := testApp(t)
	old := "---\nautomator.schedule: \"0 9 * * *\"\nmodel: local/qwen3:8b\nautomator.backends: [claude-api, codex]\n" +
		"automator.on: {watcher: cal}\nautomator.outcome: {done: Done., nothingToDo: []}\n---\nautomator.servers and model: local/x are in the body.\n"
	want := "---\nautonomator.schedule: \"0 9 * * *\"\nmodel: openai/qwen3:8b\nautonomator.backends: [api, codex]\n" +
		"autonomator.on: {stream: cal}\nautonomator.outcome: {done: Done., nothingToDo: []}\n---\nautomator.servers and model: local/x are in the body.\n"
	routine := filepath.Join(a.Layout.Routines(), "standup"+routines.Ext)
	hook := filepath.Join(a.Layout.Hooks(), "triage", "hook.prompt")
	for p, src := range map[string]string{routine: old, hook: old + "From {{event.watcher}}.\n"} {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h, _ := a.installedHash("standup")
	if err := a.installStore().Set("standup", installs.Record{Template: "t", Installed: h}); err != nil {
		t.Fatal(err)
	}
	a = a.asIfEarlier(t).asIfEarlier(t)
	for p, want := range map[string]string{routine: want, hook: want + "From {{event.stream}}.\n"} {
		if got, _ := os.ReadFile(p); string(got) != want {
			t.Errorf("%s:\n%s", p, got)
		}
	}
	f, _ := a.installStore().Load()
	if h, _ := a.installedHash("standup"); f.Installs["standup"].Installed != h {
		t.Error("the migrated install counts as edited")
	}
}

func TestAnAppNamingItsProcessGetsARunningScriptAndStaysTrusted(t *testing.T) {
	a := testApp(t)
	former := "description: Photos\nprocess: Photos  # its process\nstart: ./start\nstop: ./stop\n"
	for _, name := range []string{"albums", "photos"} {
		dir := filepath.Join(a.Layout.Apps(), name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		writeExe(t, dir, "start", "true\n")
		writeExe(t, dir, "stop", "true\n")
		if err := os.WriteFile(filepath.Join(dir, apps.DescriptionFile), []byte(former), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeExe(t, filepath.Join(a.Layout.Apps(), "albums"), "running", "true\n")
	dir := filepath.Join(a.Layout.Apps(), "photos")
	start, _ := programs.Checksum(filepath.Join(dir, "start"))
	stop, _ := programs.Checksum(filepath.Join(dir, "stop"))
	was := trust.Approval{ExternalApp: &trust.ExternalApp{Start: start, Stop: stop, Description: programs.ChecksumText(former)}}
	if err := a.trustStore().Trust(map[string]trust.Approval{"photos": was}, time.Now()); err != nil {
		t.Fatal(err)
	}

	a = a.asIfEarlier(t)
	d, err := a.FindExternalApp("photos")
	if err != nil {
		t.Fatal(err)
	}
	script, _ := os.ReadFile(d.Running)
	if d.Source != "description: Photos\nrunning: ./running\nstart: ./start\nstop: ./stop\n" || !strings.Contains(string(script), "pgrep -x 'Photos'") {
		t.Fatalf("not turned into a running script: %q, %q", d.Source, script)
	}
	if why, _, err := a.TrustProblem(ExternalAppInstallation(d)); why != "" || err != nil {
		t.Fatalf("no longer trusted: %s %v", why, err)
	}
	if raw, _ := os.ReadFile(filepath.Join(a.Layout.Apps(), "albums", apps.DescriptionFile)); string(raw) != former {
		t.Fatalf("an app whose running script is taken was changed:\n%s", raw)
	}
}

func TestTrustFromBothKeysIsKeptOnce(t *testing.T) {
	a := testApp(t)
	body := `{"schemaVersion": 1, "routines": {"standup": {"surface": {"servers": ["old"]}}, "backup": {"surface": {"servers": ["kept"]}}},
		"installations": {"standup": {"surface": {"servers": ["new"]}}}}`
	if err := os.WriteFile(a.Layout.Trust(), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	a = a.asIfEarlier(t)
	f, _, err := a.trustStore().Load()
	if err != nil {
		t.Fatal(err)
	}
	if s := f.Installations["standup"].Surface; s == nil || s.Servers[0] != "new" {
		t.Errorf("the current record lost: %+v", f.Installations["standup"])
	}
	if s := f.Installations["backup"].Surface; s == nil || s.Servers[0] != "kept" {
		t.Errorf("a record only under the former key lost: %+v", f.Installations)
	}
	if b, _ := os.ReadFile(a.Layout.Trust()); strings.Contains(string(b), `"routines"`) {
		t.Errorf("the former key is still there: %s", b)
	}
}

func TestHooksJoinTheRoutinesInRunStatus(t *testing.T) {
	a := testApp(t)
	status := `{"schemaVersion": 2, "routines": [{"name": "standup", "enabled": true}],
		"hooks": [{"name": "open-meet", "enabled": true, "stream": "cal", "lastRun": {"id": "r1", "startedAt": "2026-12-01T09:00:00Z", "outcome": "failed"}}]}`
	if err := os.WriteFile(a.Layout.RunStatus(), []byte(status), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(a.Layout.Red(), []byte(`["hook:open-meet", "routine:standup", "stream:cal"]`), 0o600); err != nil {
		t.Fatal(err)
	}
	a = a.asIfEarlier(t)
	s, err := runstatus.Load(a.Layout.RunStatus())
	if err != nil {
		t.Fatal(err)
	}
	if e := s.Entry("open-meet"); e.Stream != "cal" || e.LastRun == nil || e.LastRun.ID != "r1" || s.Entry("standup").Name == "" {
		t.Errorf("run status: %+v", s.Routines)
	}
	if b, _ := os.ReadFile(a.Layout.Red()); !strings.Contains(string(b), `"routine:open-meet"`) || strings.Contains(string(b), "hook:") {
		t.Errorf("red: %s", b)
	}
}

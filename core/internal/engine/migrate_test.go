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
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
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
	h, _ := a.installedHash(templates.KindRoutine, "standup")
	if err := a.installStore().Set("standup", installs.Record{Template: "t", Kind: templates.KindRoutine, Installed: h}); err != nil {
		t.Fatal(err)
	}
	a = a.asIfEarlier(t).asIfEarlier(t)
	for p, want := range map[string]string{routine: want, hook: want + "From {{event.stream}}.\n"} {
		if got, _ := os.ReadFile(p); string(got) != want {
			t.Errorf("%s:\n%s", p, got)
		}
	}
	f, _ := a.installStore().Load()
	if h, _ := a.installedHash(templates.KindRoutine, "standup"); f.Installs["standup"].Installed != h {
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

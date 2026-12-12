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
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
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
	routine := filepath.Join(a.Layout.Routines(), "standup"+prompts.Ext)
	hook := filepath.Join(a.Layout.Data(), "hooks", "triage", "hook.prompt")
	for p, src := range map[string]string{routine: old, hook: old + "From {{event.watcher}}.\n"} {
		writeFile(t, p, src)
	}
	h, _ := templates.FileHash(routine)
	if err := a.installStore().Set("standup", installs.Record{Template: "t", Installed: h}); err != nil {
		t.Fatal(err)
	}
	a = a.asIfEarlier(t).asIfEarlier(t)
	routine = filepath.Join(a.Layout.Routines(), "standup", routines.PromptFile)
	hook = filepath.Join(a.Layout.Routines(), "triage", routines.PromptFile)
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
	if v := a.AppView("photos"); !v.Trusted {
		t.Fatalf("no longer trusted: %+v", v)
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
	f, err := a.trustStore().Load()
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

func TestEveryRoutineMovesIntoItsOwnFolderAndKeepsWhatItHad(t *testing.T) {
	a := testApp(t)
	data := a.Layout.Data()
	prompt := "---\nautonomator.schedule: \"0 9 * * *\"\nautonomator.outcome: {done: Done., nothingToDo: []}\n---\nGo.\n"
	writeFile(t, filepath.Join(a.Layout.Routines(), "standup.prompt"), prompt)
	writeFile(t, filepath.Join(a.Layout.Routines(), "_about-me.prompt"), "I am me.")
	backup := filepath.Join(data, "programs", "backup")
	writeFile(t, filepath.Join(backup, "program.yaml"), "executable: ./prog\nwrites: true\nschedule: \"0 2 * * *\"\nsecrets:\n  - name: token\n")
	writeExe(t, backup, "prog", "true\n")
	meet := filepath.Join(data, "hooks", "open-meet")
	writeFile(t, filepath.Join(meet, "hook.yaml"), "executable: ./act\nwrites: false\non: {stream: cal}\n")
	writeExe(t, meet, "act", "true\n")
	writeFile(t, filepath.Join(data, "program-data", "backup", "kept"), "x")
	writeFile(t, filepath.Join(data, "hook-data", "open-meet", "kept"), "y")
	writeFile(t, a.Layout.Config(), "settings:\n  hooks.open-meet.rate: 3\n  hooks.open-meet.enabled: true\n  routines.backup.enabled: false\n")
	for key, v := range map[string]string{"program/backup/token": "t1", "hook/open-meet/key": "k1"} {
		if err := a.Plugins.Secrets.Set(key, v); err != nil {
			t.Fatal(err)
		}
	}
	sums := map[string]string{}
	for name, path := range map[string]string{"backup": filepath.Join(backup, "prog"), "open-meet": filepath.Join(meet, "act")} {
		sums[name], _ = programs.Checksum(path)
	}
	approvals := map[string]trust.Approval{
		"standup":   {Surface: &trust.Surface{}},
		"backup":    {Program: &trust.Program{Executable: sums["backup"], Description: programs.ChecksumText("executable: ./prog\nwrites: true\nschedule: \"0 2 * * *\"\nsecrets:\n  - name: token\n"), Writes: true, Secrets: []string{"token"}}},
		"open-meet": {Program: &trust.Program{Executable: sums["open-meet"], Description: programs.ChecksumText("executable: ./act\nwrites: false\non: {stream: cal}\n")}, Trigger: &trust.Trigger{Stream: "cal"}},
	}
	if err := a.trustStore().Trust(approvals, time.Now()); err != nil {
		t.Fatal(err)
	}
	h, _ := dirHash(backup)
	if err := a.installStore().Set("backup", installs.Record{Template: "t", Installed: h}); err != nil {
		t.Fatal(err)
	}

	a = a.asIfEarlier(t)
	for _, gone := range []string{"programs", "hooks", "program-data", "hook-data", "routines/standup.prompt"} {
		if exists(filepath.Join(data, gone)) {
			t.Errorf("%s is still there", gone)
		}
	}
	for _, kept := range []string{"routines/_about-me.prompt", "routines/standup/routine.prompt", "routines/backup/routine.yaml", "routines/backup/prog",
		"routines/open-meet/routine.yaml", "routine-data/backup/kept", "routine-data/open-meet/kept"} {
		if !exists(filepath.Join(data, kept)) {
			t.Errorf("%s is missing", kept)
		}
	}
	all, broken, err := a.Runnables()
	if err != nil || len(all) != 3 || len(broken) != 0 {
		t.Fatalf("%d routines, broken %v, %v", len(all), broken, err)
	}
	for _, x := range all {
		if why, err := a.Untrusted(x); why != "" || err != nil {
			t.Errorf("%s isn't trusted any more: %s %v", x.Name(), why, err)
		}
	}
	meetX, _ := a.Runnable("open-meet")
	if c, err := a.RunConfig(meetX); err != nil || c.Rate != 3 || !c.Enabled {
		t.Errorf("its settings: %+v %v", c, err)
	}
	backupX, _ := a.Runnable("backup")
	if on, _ := a.Enabled(backupX); on {
		t.Error("the paused program was turned on")
	}
	for former, now := range map[string]string{"program/backup/token": "routine/backup/token"} {
		if _, has, _ := secrets.Lookup(a.Plugins.Secrets, former); has {
			t.Errorf("%s is still there", former)
		}
		if v, has, _ := secrets.Lookup(a.Plugins.Secrets, now); !has || v != "t1" {
			t.Errorf("%s: %q", now, v)
		}
	}
	f, _ := a.installStore().Load()
	if h, _ := a.installedHash("backup"); f.Installs["backup"].Installed != h {
		t.Error("the moved install counts as edited")
	}
}

func TestRecordsFromEarlierVersionsAreCompleted(t *testing.T) {
	a := testApp(t)
	paris := time.FixedZone("Paris", 3600)
	at := time.Date(2026, 11, 18, 9, 20, 0, 0, time.UTC)
	for name, body := range map[string]string{
		"2026-11-18T092000.json": `{"routine":"standup","kind":"llm","origin":"schedule","startedAt":"2026-11-18T09:20:00Z","finishedAt":"2026-11-18T09:21:00Z"}`,
		"2026-11-17T092000.json": `{"routine":"standup","origin":"schedule","startedAt":"2026-11-17T09:20:00Z","error":"boom"}`,
		"2026-11-16T092000.json": `{"routine":"standup","origin":"schedule","startedAt":"2026-11-16T09:20:00Z","occurrence":"` + at.In(paris).Format(time.RFC3339) + `","outcome":"success"}`,
	} {
		writeFile(t, filepath.Join(a.Layout.History(), "standup", name), body)
	}
	writeFile(t, a.Layout.Notifications(), `{"schemaVersion":1,"notifications":[{"id":"a","kind":"acknowledge","title":"t","body":"b","acknowledge":true},{"id":"b","kind":"app","title":"u","update":true},{"id":"c","kind":"routine","title":"gone"}]}`)
	a = a.asIfEarlier(t)
	got, err := history.List(a.Layout.History(), history.Filter{})
	if err != nil || len(got) != 3 {
		t.Fatalf("%+v %v", got, err)
	}
	if got[0].Outcome != runstatus.OutcomeSuccess || got[0].ID != "standup/2026-11-18T092000" || got[0].Occurrence != occurrence.Key(at) ||
		got[1].Outcome != runstatus.OutcomeFailed || got[1].Reason != "boom" || got[2].Occurrence != occurrence.Key(at) {
		t.Fatalf("records: %+v", got)
	}
	if b, _ := os.ReadFile(filepath.Join(a.Layout.History(), "standup", "2026-11-17T092000.json")); strings.Contains(string(b), `"error"`) {
		t.Errorf("the former error stayed: %s", b)
	}
	f, err := notifications.Load(a.Layout.Notifications())
	if err != nil || len(f.Notifications) != 2 || f.Notifications[0].Source != notifications.SourceRun || f.Notifications[1].Source != notifications.SourceSystem ||
		f.Notifications[0].Action != "show-app" || f.Notifications[1].Action != "show-updates" {
		t.Fatalf("notifications: %+v %v", f, err)
	}
}

func TestTrustRecordsLoseTheirFormerKeysAndStayTrusted(t *testing.T) {
	a := testApp(t)
	x := writePrompt(t, a, "agenda", "")
	ap, _ := x.approval(a)
	rec := `{"schemaVersion":1,"installations":{"agenda":{"surface":{"servers":[],"tools":[]},"consents":["the calendars permission"],"permissions":["calendars"],"holds":["photos"],"trustedAt":"2026-11-01T09:00:00Z"}}}`
	writeFile(t, a.Layout.Trust(), rec)
	a = a.asIfEarlier(t)
	x, _ = a.Runnable("agenda")
	if why, _ := a.Untrusted(x); why != "" || ap.Surface == nil {
		t.Fatalf("no longer trusted: %s", why)
	}
	if b, _ := os.ReadFile(a.Layout.Trust()); strings.Contains(string(b), "consents") || strings.Contains(string(b), "holds") {
		t.Errorf("former keys stayed: %s", b)
	}
}

func TestNothingIsTrustedWithoutATrustFile(t *testing.T) {
	a := testApp(t)
	x := writePrompt(t, a, "standup", "autonomator.schedule: \"0 9 * * *\"\n")
	if err := os.Remove(a.Layout.Trust()); err != nil {
		t.Fatal(err)
	}
	if why, err := a.Untrusted(x); why == "" || err != nil {
		t.Fatalf("trusted without a record: %v", err)
	}
	if _, err := a.Run(t.Context(), x, RunOptions{}); err == nil || !strings.Contains(err.Error(), "isn't trusted") {
		t.Fatalf("ran for real: %v", err)
	}
	if exists(a.Layout.Trust()) {
		t.Fatal("trusting at first use came back")
	}
}

func TestUpdatingKeepsWhatWasUnmetSoHealthStays(t *testing.T) {
	a := testApp(t)
	trustedProgram(t, a, "sync", "needs: [cal-app]\nholds: [photos]\n", "true\n")
	writeFile(t, a.Layout.Unmet(), `{"sync":["engine.ExternalApp cal-app off=false","engine.ExternalApp photos off=true"]}`)
	a = a.asIfEarlier(t)
	if changed, err := recordUnmet(a); err != nil || len(changed) != 0 {
		t.Fatalf("health starts afresh for %v (%v)", changed, err)
	}
}

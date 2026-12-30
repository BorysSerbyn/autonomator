//go:build unix

package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/installs"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/providers"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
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
	routine := filepath.Join(a.Layout.Data(), "routines", "standup"+prompts.Ext)
	hook := filepath.Join(a.Layout.Data(), "hooks", "triage", "hook.prompt")
	for p, src := range map[string]string{routine: old, hook: old + "From {{event.watcher}}.\n"} {
		writeFile(t, p, src)
	}
	h, _ := templates.FileHash(routine)
	if err := a.formerInstalls().Set("standup", installs.Record{Template: "t", Installed: h}); err != nil {
		t.Fatal(err)
	}
	a = a.asIfEarlier(t).asIfEarlier(t)
	routine = filepath.Join(a.Layout.Automations(), "prompts", "standup.prompt")
	hook = filepath.Join(a.Layout.Automations(), "prompts", "triage.prompt")
	for p, want := range map[string]string{routine: want, hook: want + "From {{event.stream}}.\n"} {
		if got, _ := os.ReadFile(p); string(got) != want {
			t.Errorf("%s:\n%s", p, got)
		}
	}
	if h, err := a.installedHash("automation:standup"); err != nil || a.graph.installedOwner("standup").installed().template.Load().Installed != h {
		t.Error("the migrated install counts as edited", err)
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
		if err := os.WriteFile(filepath.Join(dir, apps.File), []byte(former), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeExe(t, filepath.Join(a.Layout.Apps(), "albums"), "running", "true\n")
	dir := filepath.Join(a.Layout.Apps(), "photos")
	start, _ := programs.Checksum(filepath.Join(dir, "start"))
	stop, _ := programs.Checksum(filepath.Join(dir, "stop"))
	was := trust.Approval{ExternalApp: &trust.ExternalApp{Start: start, Stop: stop, Description: programs.ChecksumText(former)}}
	trustFormerly(t, a, map[string]trust.Approval{"photos": was})

	a = a.asIfEarlier(t)
	d, p := a.graph.externalApp("photos").trustedDefinition()
	if p != nil {
		t.Fatal(p.What)
	}
	script, _ := os.ReadFile(d.Running)
	if d.Source() != "description: Photos\nrunning: ./running\nstart: ./start\nstop: ./stop\n" || !strings.Contains(string(script), "pgrep -x 'Photos'") {
		t.Fatalf("not turned into a running script: %q, %q", d.Source(), script)
	}
	if v := ok(asked(a).AppView("photos"))(t); !v.Trusted {
		t.Fatalf("no longer trusted: %+v", v)
	}
	if raw, _ := os.ReadFile(filepath.Join(a.Layout.Apps(), "albums", apps.File)); string(raw) != former {
		t.Fatalf("an app whose running script is taken was changed:\n%s", raw)
	}
}

func TestRunStatusFactsMoveOutAndTheFileGoes(t *testing.T) {
	a := testApp(t)
	status := `{"schemaVersion": 2, "routines": [{"name": "standup", "enabled": true}],
		"hooks": [{"name": "open-meet", "enabled": true, "stream": "cal", "gaps": 2, "lastRun": {"id": "r1", "startedAt": "2026-12-01T09:00:00Z", "outcome": "failed"}}],
		"remotes": [{"name": "homelab", "state": "connected", "since": "2026-12-01T09:00:00Z"}]}`
	if err := os.WriteFile(a.Layout.formerRunStatus(), []byte(status), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(a.Layout.in("red.json"), []byte(`["hook:open-meet", "routine:standup", "stream:cal"]`), 0o600); err != nil {
		t.Fatal(err)
	}
	writeUntrusted(t, a, "open-meet", "")
	a = a.asIfEarlier(t)
	for _, gone := range []string{"red.json", "run-status.json", "run-facts.json"} {
		if _, err := os.Stat(a.Layout.in(gone)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s is still there: %v", gone, err)
		}
	}
}

func trustFormerly(t *testing.T, a *App, approvals map[string]trust.Approval) {
	t.Helper()
	f, err := formerTrust(a.Layout)
	if err != nil {
		t.Fatal(err)
	}
	for name, ap := range approvals {
		f.Routines[name] = trust.Record{Approval: ap.Normalized(), TrustedAt: time.Now()}
	}
	if err := atomicfile.WriteJSON(a.Layout.formerTrust(), f); err != nil {
		t.Fatal(err)
	}
}

func write660(t *testing.T, a *App) {
	t.Helper()
	data := a.Layout.Data()
	writeFile(t, filepath.Join(data, "routines", "standup.prompt"), "---\nautonomator.schedule: \"0 9 * * *\"\nautonomator.outcome: {done: Done., nothingToDo: []}\n---\nGo. {{> about-me}}\n")
	writeFile(t, filepath.Join(data, "routines", "_about-me.prompt"), "I am me.")
	backup := filepath.Join(data, "programs", "backup")
	writeFile(t, filepath.Join(backup, "program.yaml"), "executable: ./prog\nwrites: true\nschedule: \"0 2 * * *\"\nsecrets:\n  - name: token\n")
	writeExe(t, backup, "prog", "true\n")
	meet := filepath.Join(data, "hooks", "open-meet")
	writeFile(t, filepath.Join(meet, "hook.yaml"), "executable: ./act\nwrites: false\non: {stream: cal}\nsecrets:\n  - name: key\n")
	writeExe(t, meet, "act", "true\n")
	writeFile(t, filepath.Join(data, "hooks", "programs", "hook.prompt"), "---\nautonomator.on: {stream: cal}\nautonomator.outcome: {done: Done., nothingToDo: []}\n---\nGo.\n")
	writeFile(t, filepath.Join(data, "program-data", "backup", "kept"), "x")
	writeFile(t, filepath.Join(data, "hook-data", "open-meet", "kept"), "y")
	writeFile(t, a.Layout.Config(), "settings:\n  hooks.open-meet.rate: 3\n  hooks.open-meet.enabled: true\n  routines.backup.enabled: false\n")
	for key, v := range map[string]string{"program/backup/token": "t1", "hook/open-meet/key": "k1"} {
		if err := a.Plugins.Secrets.Set(key, v); err != nil {
			t.Fatal(err)
		}
	}
	sum := func(path string) string { s, _ := programs.Checksum(path); return s }
	approvals := map[string]trust.Approval{
		"standup": {Surface: &trust.Surface{}},
		"backup": {Program: &trust.Program{Executable: sum(filepath.Join(backup, "prog")), Writes: true, Secrets: []string{"token"},
			Description: programs.ChecksumText("executable: ./prog\nwrites: true\nschedule: \"0 2 * * *\"\nsecrets:\n  - name: token\n")}},
		"open-meet": {Program: &trust.Program{Executable: sum(filepath.Join(meet, "act")), Secrets: []string{"key"},
			Description: programs.ChecksumText("executable: ./act\nwrites: false\non: {stream: cal}\nsecrets:\n  - name: key\n")}, Trigger: &trust.Trigger{Stream: "cal"}},
	}
	trustFormerly(t, a, approvals)
	h, _ := dirHash(backup)
	if err := a.formerInstalls().Set("backup", installs.Record{Template: "t", Installed: h}); err != nil {
		t.Fatal(err)
	}
}

func TestA660DataFolderMovesIntoTheAutomationsFolderAndKeepsWhatItHad(t *testing.T) {
	a := testApp(t)
	data := a.Layout.Data()
	write660(t, a)

	a = a.asIfEarlier(t)
	for _, gone := range []string{"programs", "hooks", "routines"} {
		if exists(filepath.Join(data, gone)) {
			t.Errorf("%s is still there", gone)
		}
	}
	for _, kept := range []string{"automations/prompts/_about-me.prompt", "automations/prompts/standup.prompt", "automations/programs/backup/automation.yaml",
		"automations/programs/backup/prog", "automations/programs/open-meet/automation.yaml", "automations/prompts/programs.prompt", "program-data/backup/kept", "hook-data/open-meet/kept"} {
		if !exists(filepath.Join(data, kept)) {
			t.Errorf("%s is missing", kept)
		}
	}
	all, err := asked(a).ListHooks(runstatus.Whose{})
	if err != nil || len(all.Rows) != 4 || len(all.Broken) != 0 {
		t.Fatalf("%d of them, broken %v, %v", len(all.Rows), all.Broken, err)
	}
	for _, name := range []string{"standup", "backup", "open-meet"} {
		x, _ := a.InstalledAutomation(name)
		if why, err := asked(a).Untrusted(x.Store(), x.Name()); !why.IsZero() || err != nil {
			t.Errorf("%s isn't trusted any more: %s %v", name, why, err)
		}
	}
	meetX, _ := a.InstalledAutomation("open-meet")
	if c, err := a.RunConfig(meetX); err != nil || c.Rate != 3 || !a.graph.automation("open-meet").enabled() || c.WorkFolder != a.Layout.ProgramData("open-meet") {
		t.Errorf("its settings: %+v %v", c, err)
	}
	backupX, _ := a.InstalledAutomation("backup")
	if a.graph.automation("backup").enabled() {
		t.Error("the paused program was turned on")
	}
	signInsRead(a)
	for name, x := range map[string]*automationDefinition{"backup": backupX, "open-meet": meetX} {
		if v := viewOf(t, a, x); v.Program == nil || len(v.Program.Secrets) != 1 || !v.Program.Secrets[0].Stored {
			t.Errorf("%s lost its secret: %+v", name, v.Program)
		}
	}
	if h, _ := a.installedHash("automation:backup"); a.graph.installedOwner("backup").installed().template.Load().Installed != h {
		t.Error("the moved install counts as edited")
	}
}

type failingSecrets struct {
	secrets.Store
	failing bool
}

func (s *failingSecrets) Get(key string) (string, error) {
	if s.failing {
		return "", errors.New("secrets.json.lock is a directory")
	}
	return s.Store.Get(key)
}

func TestAMigrationThatFailsStopsThereAndARetryCompletesIt(t *testing.T) {
	a := testApp(t)
	write660(t, a)
	if err := os.Remove(a.Layout.Migrated()); err != nil {
		t.Fatal(err)
	}
	store := &failingSecrets{Store: a.Plugins.Secrets, failing: true}
	if err := a.Layout.migrate(store, nil); err == nil {
		t.Fatal("a migration whose secrets can't be read succeeded")
	}
	if !exists(filepath.Join(a.Layout.Data(), "programs", "backup")) || migratedUpTo(a.Layout) >= len(migrations) {
		t.Fatal("the steps after the failed one ran")
	}
	store.failing = false
	if err := a.Layout.migrate(store, nil); err != nil {
		t.Fatal(err)
	}
	b := NewApp(a.Layout, store)
	withGraph(b)
	x, err := b.InstalledAutomation("backup")
	if err != nil {
		t.Fatal(err)
	}
	signInsRead(b)
	if v := viewOf(t, b, x); v.Program == nil || !v.Program.Secrets[0].Stored {
		t.Fatalf("signed out after the retry: %+v", v.Program)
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
	writeFile(t, a.Layout.formerNotifications(), `{"schemaVersion":1,"notifications":[{"id":"20261118T092000-000000000000000a","kind":"acknowledge","title":"t","body":"b","acknowledge":true},{"id":"20261118T092000-000000000000000b","kind":"app","title":"u","update":true},{"id":"c","kind":"routine","title":"gone"}]}`)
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
	f, err := asked(a).Notifications(notifications.Which{Whose: runstatus.Whose{Own: true}})
	if err != nil || len(f.Notifications) != 2 || f.Notifications[0].Source != notifications.SourceRun || f.Notifications[1].Source != notifications.SourceSystem ||
		f.Notifications[0].Action != "show-app" || f.Notifications[1].Action != "show-updates" {
		t.Fatalf("notifications: %+v %v", f, err)
	}
}

func TestNothingIsTrustedWithoutATrustRecord(t *testing.T) {
	a := testApp(t)
	x := writePrompt(t, a, "standup", "autonomator.schedule: \"0 9 * * *\"\n")
	n := a.graph.automation("standup")
	n.trusted.Store(nil)
	told(t, a)
	if why, err := asked(a).Untrusted(x.Store(), x.Name()); why.IsZero() || err != nil {
		t.Fatalf("trusted without a record: %v", err)
	}
	if err := n.mayRun(x, false); err == nil || !strings.Contains(err.Error(), "isn't trusted to run for real") {
		t.Fatalf("ran for real: %v", err)
	}
	if exists(a.Layout.formerTrust()) {
		t.Fatal("trusting at first use came back")
	}
}

func TestTheUnmetFileGoes(t *testing.T) {
	a := testApp(t)
	writeFile(t, a.Layout.formerUnmet(), `{"sync":["engine.ExternalApp cal-app off=false"]}`)
	a = a.asIfEarlier(t)
	if exists(a.Layout.formerUnmet()) {
		t.Fatal("unmet.json stayed")
	}
}

func TestAnAppWhoseRunningScriptIsTakenStaysAsItWasAndTheRestMoves(t *testing.T) {
	a := testApp(t)
	write660(t, a)
	dir := filepath.Join(a.Layout.Apps(), "albums")
	former := "description: Albums\nprocess: Albums\nstart: ./start\nstop: ./stop\n"
	writeFile(t, filepath.Join(dir, apps.File), former)
	writeExe(t, dir, "start", "true\n")
	writeExe(t, dir, "stop", "true\n")
	writeExe(t, dir, "running", "echo mine\n")

	a = a.asIfEarlier(t)
	if err := a.graph.dataFolder().converted.Load().failed; err != nil {
		t.Fatalf("one app stopped the conversion: %v", err)
	}
	if all, _ := asked(a).ListHooks(runstatus.Whose{}); len(all.Rows) != 4 {
		t.Fatalf("%d automations after the conversion", len(all.Rows))
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, apps.File)); string(raw) != former {
		t.Fatalf("the app was changed:\n%s", raw)
	}
	if left := a.Layout.leftUnconverted(); len(left) != 1 || !strings.Contains(left[0], "albums") {
		t.Fatalf("left as it was: %q", left)
	}
	if !hasFinding(t, a, "albums") {
		t.Fatal("doctor doesn't say the app was left as it was")
	}
}

func TestAnAutomationWhoseNewPlaceIsTakenStaysWhereItWasAndTheRestMove(t *testing.T) {
	a := testApp(t)
	write660(t, a)
	data := a.Layout.Data()
	mine := "---\nautonomator.outcome: {done: Done., nothingToDo: []}\n---\nMine.\n"
	writeFile(t, filepath.Join(data, "automations", "prompts", "standup.prompt"), mine)

	a = a.asIfEarlier(t)
	if err := a.graph.dataFolder().converted.Load().failed; err != nil {
		t.Fatalf("one automation stopped the conversion: %v", err)
	}
	if !exists(filepath.Join(data, "routines", "standup.prompt")) || !exists(filepath.Join(data, "automations", "programs", "backup", "automation.yaml")) {
		t.Fatal("the conflicting one moved, or the rest didn't")
	}
	if raw, _ := os.ReadFile(filepath.Join(data, "automations", "prompts", "standup.prompt")); string(raw) != mine {
		t.Fatal("what was in its place was overwritten")
	}
	left := a.Layout.leftUnconverted()
	if len(left) != 1 || !strings.Contains(left[0], filepath.Join("routines", "standup.prompt")) || strings.Contains(left[0], ".moving-") {
		t.Fatalf("left as it was: %q", left)
	}
	if err := os.Remove(filepath.Join(data, "automations", "prompts", "standup.prompt")); err != nil {
		t.Fatal(err)
	}
	a = a.reloaded(t)
	if !exists(filepath.Join(data, "automations", "prompts", "standup.prompt")) || len(a.Layout.leftUnconverted()) != 0 {
		t.Fatalf("not moved once its place was free: %q", a.Layout.leftUnconverted())
	}
}

func hasFinding(t *testing.T, a *App, text string) bool {
	t.Helper()
	_ = sensedNow(a, a.graph.dataFolder(), readDataFolder)
	return slices.ContainsFunc(judgedStatus(t, a, time.Now()).Reaching(), func(r runstatus.Reason) bool { return strings.Contains(r.Text, text) })
}

func TestA660HookNamedPromptsKeepsItsNameWhenItMovesOnARetry(t *testing.T) {
	a := testApp(t)
	data := a.Layout.Data()
	writeFile(t, filepath.Join(data, "hooks", "prompts", "hook.prompt"), "---\nautonomator.on: {stream: cal}\nautonomator.outcome: {done: Done., nothingToDo: []}\n---\nHi.\n")
	taken := filepath.Join(data, "automations", "prompts", "prompts.prompt")
	writeFile(t, taken, "---\nautonomator.outcome: {done: Done., nothingToDo: []}\n---\nMine.\n")

	a = a.asIfEarlier(t)
	if len(a.Layout.leftUnconverted()) == 0 || !exists(filepath.Join(data, "hooks", "prompts", "hook.prompt")) || !hasFinding(t, a, filepath.Join("hooks", "prompts")) {
		t.Fatalf("the conflicting hook moved, or isn't reported: %q", a.Layout.leftUnconverted())
	}
	if err := os.Remove(taken); err != nil {
		t.Fatal(err)
	}
	a = a.reloaded(t)
	if x, err := a.InstalledAutomation("prompts"); err != nil || x.On == nil {
		t.Fatalf("the hook prompts isn't there after the retry: %v (left: %q)", err, a.Layout.leftUnconverted())
	}
	if _, err := a.InstalledAutomation("hook"); err == nil || len(a.Layout.leftUnconverted()) != 0 {
		t.Fatalf("renamed, or still left: %q", a.Layout.leftUnconverted())
	}
}

func TestWhatCantBeMovedStaysInDoctor(t *testing.T) {
	a := testApp(t)
	data := a.Layout.Data()
	writeFile(t, filepath.Join(data, "hooks", "notes.txt"), "mine\n")

	a = a.asIfEarlier(t)
	if len(a.Layout.leftUnconverted()) == 0 {
		t.Fatal("a file left under hooks/ isn't reported")
	}
}

func TestARemotesWindowAndItsShownMarkGoOnce(t *testing.T) {
	a := testApp(t)
	old, kept := a.Layout.formerRemoteNotifications("homelab"), a.Layout.formerRemoteNotifications("nas")
	shown := filepath.Join(filepath.Dir(old), "homelab.shown.json")
	writeFile(t, old, `{"notifications":[{"id":"a","title":"t"}],"count":1,"waiting":0}`)
	writeFile(t, shown, `{"delivered":{}}`)
	writeFile(t, kept, `{"schemaVersion":1,"notifications":[{"id":"b","title":"u"}]}`)
	a.asIfEarlier(t)
	if exists(old) || exists(shown) || exists(kept) {
		t.Fatalf("window %v, shown %v, a stream's copy %v", exists(old), exists(shown), exists(kept))
	}
}

func TestAnOldFinishSetupNotificationGoes(t *testing.T) {
	a := testApp(t)
	writeFile(t, a.Layout.formerNotifications(), `{"schemaVersion":1,"notifications":[{"id":"20261118T092000-0000000000000005","title":"Finish setting up","action":"show-setup"},{"id":"20261118T092000-000000000000000c","title":"kept","action":"show-app"}]}`)
	a = a.asIfEarlier(t)
	f, err := asked(a).Notifications(notifications.Which{Whose: runstatus.Whose{Own: true}})
	if err != nil || len(f.Notifications) != 1 || f.Notifications[0].Title != "kept" {
		t.Fatalf("%+v %v", f, err)
	}
}

func TestANotificationsOldWordsBecomeItsTitleAndBody(t *testing.T) {
	a := testApp(t)
	old := `{"schemaVersion":1,"notifications":[{"id":"20261118T092000-000000000000000d","title":"","says":{"parts":[{"text":"standup failed"}]},"bodySays":{"parts":[{"text":"` + strings.Repeat("x", 300) + `"}]},"action":"show-app"},{"id":"20261118T092000-000000000000000e","title":"kept","says":{"parts":[{"text":"other"}]}}]}`
	remote := a.Layout.formerRemoteNotifications("homelab")
	writeFile(t, a.Layout.formerNotifications(), old)
	writeFile(t, remote, old)
	a = a.asIfEarlier(t)
	if exists(a.Layout.formerState()) || exists(remote) {
		t.Fatalf("state.json %v, a remote's copy %v", exists(a.Layout.formerState()), exists(remote))
	}
	f, _ := asked(a).Notifications(notifications.Which{Whose: runstatus.Whose{Own: true}})
	if len(f.Notifications) != 2 {
		t.Fatalf("%+v", f)
	}
	if w, k := f.Notifications[0], f.Notifications[1]; w.Title != "standup failed" || w.Body != strings.Repeat("x", 240)+"…" || k.Title != "kept" {
		t.Errorf("%+v %+v", w, k)
	}
}

func TestAnOldRecordsWritesBecomeItsCalls(t *testing.T) {
	a := testApp(t)
	old := filepath.Join(a.Layout.History(), "standup", "2026-11-18T092000.json")
	both := filepath.Join(a.Layout.History(), "standup", "2026-11-19T092000.json")
	writeFile(t, old, `{"id":"standup/2026-11-18T092000","routine":"standup","origin":"schedule","startedAt":"2026-11-18T09:20:00Z","outcome":"success",`+
		`"result":{"text":"done","writes":[{"tool":"slack/send","server":"slack","args":{"text":"hi"}},{"tool":"jira/create","args":{},"error":"denied"}],"backend":"api"}}`)
	writeFile(t, both, `{"id":"standup/2026-11-19T092000","routine":"standup","origin":"schedule","startedAt":"2026-11-19T09:20:00Z","outcome":"success",`+
		`"result":{"text":"done","writes":[{"tool":"slack/send","args":{}}],"calls":[{"tool":"slack/read","args":{},"write":false},{"tool":"slack/send","args":{},"write":true}],"backend":"api"}}`)
	a.asIfEarlier(t)
	var e history.Entry
	if b, err := os.ReadFile(old); err != nil || json.Unmarshal(b, &e) != nil {
		t.Fatal(err)
	}
	want := []llm.Call{{Tool: "slack/send", Server: "slack", Args: map[string]any{"text": "hi"}, Write: true}, {Tool: "jira/create", Args: map[string]any{}, Write: true, Error: "denied"}}
	if !reflect.DeepEqual(e.Result.Calls, want) {
		t.Fatalf("%+v", e.Result)
	}
	if b, err := os.ReadFile(both); err != nil || json.Unmarshal(b, &e) != nil || len(e.Result.Calls) != 2 || e.Result.Calls[0].Tool != "slack/read" {
		t.Fatalf("a record with calls changed: %+v %v", e.Result, err)
	}
}

func TestRemotesKeptOnlyWhileFollowed(t *testing.T) {
	a := testApp(t)
	cache := filepath.Join(a.Layout.in("remotes"), "homelab.json")
	writeFile(t, cache, `{"name":"homelab","state":"connected"}`)
	writeFile(t, a.Layout.formerState(), `{"core":{"notifications":{"":{"notifications":[{"id":"20261118T092000-000000000000000a","title":"mine"}]},"homelab":{"notifications":[{"id":"t","title":"theirs"}]}}}}`)
	a = a.asIfEarlier(t)
	if f, _ := asked(a).Notifications(notifications.Which{Whose: runstatus.Whose{Own: true}}); exists(cache) || len(f.Notifications) != 1 || f.Notifications[0].Title != "mine" {
		t.Fatalf("cache %v, %+v", exists(cache), f)
	}
}

func TestARedTheReactorHadToldIsntToldAgainAfterAnUpgrade(t *testing.T) {
	a := testApp(t)
	step := slices.IndexFunc(migrations, func(m migration) bool {
		return reflect.ValueOf(m).Pointer() == reflect.ValueOf(openRedsOnTheReporter).Pointer()
	})
	writeFile(t, a.Layout.formerState(), `{"reactor:notify of status changes": {"automation:r": {"health": "error", "red": true, "told": true}, "automation:s": {"told": false}}}`)
	writeFile(t, a.Layout.Migrated(), strconv.Itoa(step))
	restarted(a)
	if told := toldRed(a.graph); !slices.Equal(told, []string{"automation:r"}) {
		t.Fatalf("told red: %q", told)
	}
}

func TestDismissedAndBackfilledTimesBecomeGaps(t *testing.T) {
	a := testApp(t)
	x := writePrompt(t, a, "sheet", "autonomator.schedule: \"0 9 * * *\"\nautonomator.each-run: stands-alone\n")
	day := time.Now().AddDate(0, 0, -2).Truncate(24 * time.Hour).Add(9 * time.Hour)
	key := func(t time.Time) string { return t.UTC().Format(time.RFC3339) }
	dismissed, backfilled := filepath.Join(a.Layout.in("dismissed"), "sheet.json"), filepath.Join(a.Layout.in("backfilled"), "sheet.json")
	writeFile(t, dismissed, fmt.Sprintf(`{%q: %q}`, key(day.AddDate(0, 0, 1)), key(time.Now())))
	writeFile(t, backfilled, fmt.Sprintf(`[%q, %q]`, key(day), key(day.AddDate(0, 0, 1))))
	writeFile(t, filepath.Join(a.Layout.in("backfilled"), "broken.json"), `{`)
	writeFile(t, a.Layout.in("scheduler-state.json"), `{"version": 2}`)
	a = a.asIfEarlier(t)
	if gaps := ok(asked(a).Gaps(x.Name(), time.Now()))(t); exists(dismissed) || exists(backfilled) || len(gaps) != 1 || !gaps[0].At.Equal(day) || gaps[0].Origin != occurrence.Backfill {
		t.Fatalf("files left %v %v, gaps %+v", exists(dismissed), exists(backfilled), gaps)
	}
	if !a.dismissedOf("sheet")[key(day.AddDate(0, 0, 1))] {
		t.Fatal("the dismissed time isn't a dismissed gap")
	}
	if left := a.Layout.leftUnconverted(); len(left) != 1 || !strings.Contains(left[0], "broken.json") {
		t.Fatalf("left %q", left)
	}
}

func TestTheDaemonMovesGapMarksLeftForItIntoWhatItHolds(t *testing.T) {
	a := testApp(t)
	x := writePrompt(t, a, "sheet", "autonomator.schedule: \"0 9 * * *\"\nautonomator.each-run: stands-alone\n")
	unlock, err := filelock.Lock(a.Layout.DaemonLock(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	missed := time.Now().AddDate(0, 0, -1).Truncate(time.Hour)
	missedAt(t, a, "sheet", missed, missed.Add(-time.Hour))
	dismissed := filepath.Join(a.Layout.in("dismissed"), "sheet.json")
	writeFile(t, dismissed, fmt.Sprintf(`{%q: %q}`, occurrence.Key(missed), occurrence.Key(time.Now())))
	writeFile(t, a.Layout.in("scheduler-state.json"), `{"version": 2}`)
	step := slices.IndexFunc(migrations, func(m migration) bool {
		return reflect.ValueOf(m).Pointer() == reflect.ValueOf(gapMarksInState).Pointer()
	})
	writeFile(t, a.Layout.Migrated(), strconv.Itoa(step))
	if err := a.Layout.migrate(a.Plugins.Secrets, nil); err != nil || !exists(dismissed) {
		t.Fatalf("a command moved what the daemon holds: %v", err)
	}
	if err := a.Layout.migrate(nil, a.graph); err != nil {
		t.Fatal(err)
	}
	if gaps := ok(asked(a).Gaps(x.Name(), time.Now()))(t); exists(dismissed) || len(gaps) != 1 || !gaps[0].At.Equal(missed.Add(-time.Hour)) || len(a.Layout.leftUnconverted()) != 0 {
		t.Fatalf("file left %v, gaps %+v, left %q", exists(dismissed), gaps, a.Layout.leftUnconverted())
	}
}

func TestTheShippedAppEventsStreamGivesWayToTheBuiltInOneAndAStreamOfMineStays(t *testing.T) {
	a := testApp(t)
	shipped, mine := filepath.Join(a.Layout.Streams(), formerAppEvents), filepath.Join(t.TempDir(), formerAppEvents)
	for _, dir := range []string{shipped, mine} {
		writeFile(t, filepath.Join(dir, "stream.yaml"), "executable: ./events\nmode: live\n")
	}
	writeFile(t, filepath.Join(shipped, "events"), formerAppEventsScript)
	writeFile(t, filepath.Join(mine, "events"), "#!/bin/sh\nexec mine\n")
	if err := a.formerInstalls().Set(formerAppEvents, installs.Record{Template: formerAppEvents}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, a.Layout.formerStreamState(), `{"version": 1, "streams": {"app-events": {"cursor": "c", "seen": {"n": "2026-12-18T09:00:00Z"}, "error": "unknown command", "errorAt": "2026-12-18T09:00:00Z"}}}`)
	a = a.asIfEarlier(t)
	if o := a.graph.at(Streams, formerAppEvents); exists(shipped) || o != nil {
		t.Fatalf("left %v, %+v", exists(shipped), o)
	}
	if log := started(a, formerAppEvents); exists(a.Layout.formerStreamState()) || log.Failing() != nil || log.Cursor() != "c" {
		t.Fatalf("it reads from %q, failing of %+v", log.Cursor(), log.Failing())
	}

	if err := os.Rename(mine, shipped); err != nil {
		t.Fatal(err)
	}
	a = a.asIfEarlier(t)
	if found, err := a.FindStream(formerAppEvents); !exists(shipped) || err != nil || a.hearsBuiltIn(found.Name()) {
		t.Fatalf("a stream of mine: left %v, %v", exists(shipped), err)
	}
}

func TestTheClocksFileMovesIntoState(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "sheet", "autonomator.schedule: \"0 9 * * *\"\nautonomator.each-run: stands-alone\n")
	file := a.Layout.in("scheduler-state.json")
	ticked, since := time.Now().Add(-time.Hour).Truncate(time.Second), time.Now().AddDate(0, 0, -3)
	writeFile(t, file, fmt.Sprintf(`{"version": 2, "ticked": %q, "routines": {"sheet": {"heard": %q}}, "on": {"sheet": {"schedule": "0 9 * * *", "since": %q}}}`,
		ticked.Format(time.RFC3339), ticked.Format(time.RFC3339), since.Format(time.RFC3339)))
	a = a.asIfEarlier(t)
	if m := a.graph.toDo("sheet").isAt(); exists(file) || m.Heard == nil || !m.Heard.Equal(ticked) {
		t.Fatalf("file left %v, marks %+v", exists(file), m)
	}
	if l := a.graph.toDo("sheet").isAt().Listening; l == nil || !l.Since.Equal(ticked) {
		t.Fatalf("it listens from %+v, want the last tick", l)
	}
	var missed []string
	for e := range (occurrence.Listening{Schedule: "0 9 * * *", Since: since}).Replay("sheet", ticked) {
		missed = append([]string{e.Key()}, missed...)
	}
	var gaps []string
	for _, g := range ok(asked(a).Gaps("sheet", time.Now()))(t) {
		gaps = append(gaps, g.Occurrence)
	}
	if len(missed) == 0 || !slices.Equal(gaps, missed) {
		t.Fatalf("gaps %v, want the times it missed while it listened: %v", gaps, missed)
	}
}

func TestHistoryReadAgainForWhatItLeftAddsNothingTwice(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "sheet", "autonomator.schedule: \"0 9 * * *\"\nautonomator.each-run: stands-alone\n")
	started := time.Now().Add(-time.Hour)
	missed := time.Now().AddDate(0, 0, -1).Truncate(24 * time.Hour).Add(9 * time.Hour)
	runs, _ := history.Runs(a.Layout.History(), "sheet", archive.Keep[history.Entry]{})
	for _, e := range []history.Entry{
		{Run: runstatus.Run{Hook: "sheet", Origin: occurrence.StoredClock, Occurrence: occurrence.Key(missed), StartedAt: missed, Outcome: runstatus.OutcomeFailed}},
		{Run: runstatus.Run{Hook: "sheet", StartedAt: started, Outcome: runstatus.OutcomeSuccess}, Result: &llm.Result{Backend: "api", CostUSD: 2}},
	} {
		if _, err := runs.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(a.Layout.History(), "sheet", archive.Stamp(started.Add(time.Minute))+".json"), "not a run")
	worked(t, providers.Write(a.Layout.Providers(), "anthropic", map[string]string{"url": "https://api.anthropic.com"}))
	a = a.asIfEarlier(t)
	if gaps := ok(asked(a).Gaps("sheet", time.Now()))(t); len(gaps) != 1 {
		t.Fatalf("gaps: %+v", gaps)
	}
	if _, err := asked(a).Dismiss("sheet", "", true, time.Now()); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := a.Layout.migrate(nil, a.graph); err != nil {
			t.Fatal(err)
		}
	}
	if left := a.Layout.leftUnconverted(); len(left) == 0 || !strings.Contains(left[0], "not a run") && !strings.Contains(left[0], "can't be read") {
		t.Fatalf("left %q", left)
	}
	if runs := a.graph.spending().on("anthropic", started.Add(-time.Minute)); len(runs) != 1 || runs[0].CostUSD != 2 || len(a.graph.spending().on("work", time.Time{})) > 0 {
		t.Fatalf("spend: %+v", runs)
	}
	if gaps := ok(asked(a).Gaps("sheet", time.Now()))(t); len(gaps) != 0 {
		t.Fatalf("a dismissed gap is back: %+v", gaps)
	}
}

func TestANotificationThatCantBeMovedIsMovedOnceWhenItCan(t *testing.T) {
	a := testApp(t)
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	writePrompt(t, a, "sheet", "autonomator.schedule: \"0 9 * * *\"\n")
	writeFile(t, a.Layout.formerState(), `{"core":{"notifications":{"notifications":[`+
		`{"id":"20261201T090000-0000000000000001","at":"2026-12-01T09:00:00Z","source":"run","title":"one","routine":"sheet","acknowledge":true},`+
		`{"id":"20261201T090100-0000000000000002","at":"2026-12-01T09:01:00Z","source":"system","title":"two","action":"show-app"}]}}}`)
	if err := os.MkdirAll(a.Layout.Notices(), 0o500); err != nil {
		t.Fatal(err)
	}
	a = a.asIfEarlier(t)
	if left, kept := a.Layout.leftUnconverted(), a.graph.notifyTool().notices().Kept(); len(left) != 1 || len(kept) != 0 {
		t.Fatalf("left %q, kept %+v", left, kept)
	}
	if err := os.Chmod(a.Layout.Notices(), 0o700); err != nil {
		t.Fatal(err)
	}
	earlier, _ := archive.Open(a.Layout.Notices(), archive.Keep[notifications.Notification]{})
	if _, err := earlier.Append(notifications.Notification{At: at, Source: notifications.SourceRun, Title: "one", Target: runstatus.Target{Hook: "sheet"}, Acknowledge: true}); err != nil {
		t.Fatal(err)
	}
	if err := a.Layout.migrate(nil, a.graph); err != nil {
		t.Fatal(err)
	}
	f, err := asked(a).Notifications(notifications.Which{Whose: runstatus.Whose{Own: true}, Older: true})
	if err != nil || len(f.Notifications) != 2 || f.Notifications[0].Title != "one" || f.Notifications[1].Title != "two" || len(a.Layout.leftUnconverted()) != 0 {
		t.Fatalf("%+v %v, left %q", f, err, a.Layout.leftUnconverted())
	}
	if f.Notifications[0].Waiting {
		t.Fatal("one the first try moved, and that I acknowledged since, waits again")
	}
}

func TestTheAppsNotificationsMoveToTheToolUnderTheirIDsAndWaitOnWhatAsked(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "sheet", "autonomator.schedule: \"0 9 * * *\"\nautonomator.each-run: stands-alone\n")
	writeFile(t, a.Layout.formerState(), `{"core":{"notifications":{"notifications":[`+
		`{"id":"20261201T090000-000000000000000f","at":"2026-12-01T09:00:00Z","source":"system","title":"told","action":"show-app"},`+
		`{"id":"20261201T090100-000000000000001a","at":"2026-12-01T09:01:00Z","source":"run","title":"asks","routine":"sheet","acknowledge":true}]}}}`)
	a = a.asIfEarlier(t)
	f, err := asked(a).Notifications(notifications.Which{Whose: runstatus.Whose{Own: true}, Older: true})
	if err != nil || len(f.Notifications) != 2 || f.Notifications[0].ID != "20261201T090000-000000000000000f" || f.Notifications[1].ID != "20261201T090100-000000000000001a" {
		t.Fatalf("%+v %v", f, err)
	}
	if exists(a.Layout.formerState()) {
		t.Fatal("state.json is still there")
	}
	if r := problemSaying(judgedStatus(t, a, time.Now()).Reaching(), "sheet: 1 notification waits for me to acknowledge it"); r == nil || !f.Notifications[1].Waiting {
		t.Fatal("what asked doesn't wait")
	}
}

func TestWhatAStreamHadReadMovesToItsLogOnce(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "true\n")
	a.graph.savedAtStop()
	hour, week := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339), time.Now().AddDate(0, 0, -8).UTC().Format(time.RFC3339)
	cal := must(atomicfile.ReadStates(a.Layout.StateOf("stream:cal")))
	cal["read"] = json.RawMessage(fmt.Sprintf(`{"cursor": "c", "lastEventAt": %q, "error": "went away", "seen": {"a": %q, "old": %q}}`, hour, hour, week))
	if err := os.RemoveAll(a.Layout.in("state")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, a.Layout.formerState(), string(must(json.Marshal(map[string]any{"stream:cal": cal,
		"stream:gone":  json.RawMessage(fmt.Sprintf(`{"read": {"seen": {"x": %q}}}`, hour)),
		"stream:quiet": json.RawMessage(`{"read": {"cursor": "q", "lastEventAt": "2026-11-01T09:00:00Z"}}`)}))))
	step := slices.IndexFunc(migrations, func(m migration) bool {
		return reflect.ValueOf(m).Pointer() == reflect.ValueOf(stateFiles).Pointer()
	})
	writeFile(t, a.Layout.Migrated(), strconv.Itoa(step))
	a = a.reloaded(t)
	if b, _ := os.ReadFile(a.Layout.StateOf("stream:cal")); bytes.Contains(b, []byte(`"read"`)) || a.graph.streamLog("cal").Cursor() != "c" || a.graph.streamLog("cal").Failing() == nil || a.graph.streamLog("cal").Failing().Error != "went away" {
		t.Fatalf("it still holds what it read, or lost the rest: %s", b)
	}
	if quiet := ok(streams.OpenLog(a.Layout.StreamLog("quiet")))(t); quiet.Cursor() != "q" {
		t.Fatalf("a quiet stream reads from %q", quiet.Cursor())
	}
	for stream, want := range map[string]int{"cal": 1, "gone": 1, "quiet": 1} {
		if files, _ := os.ReadDir(a.Layout.StreamLog(stream)); len(files) != want {
			t.Fatalf("%s's archive: %v", stream, files)
		}
	}
	if left := a.graph.streamLog("cal").ToHandOn(); len(left) != 0 {
		t.Fatalf("what it had seen is handed on again: %v", left)
	}
	if fresh, _ := a.graph.streamLog("cal").New([]occurrence.Observed{{ID: "a"}, {ID: "old"}}, "", time.Now(), streams.NotWanted); len(fresh) != 1 || fresh[0].ID != "old" {
		t.Fatalf("what the stream saw before is still seen, and only within a week: %+v", fresh)
	}
}

func TestAStreamIsntReadUntilAnUpgradeThatCouldntMoveItsCursorHas(t *testing.T) {
	for why, blocked := range map[string]func(Layout) string{
		"its log can't be written": func(l Layout) string { return l.StreamLog("cal") },
		"no upgrade can run":       Layout.Locks,
	} {
		t.Run(why, func(t *testing.T) {
			a := testApp(t)
			addStream(t, a, "cal", "executable: ./watch\nmode: poll\n", "true\n")
			a.graph.savedAtStop()
			path := a.Layout.StateOf("stream:cal")
			cal := must(atomicfile.ReadStates(path))
			cal["read"] = json.RawMessage(`{"cursor": "c"}`)
			writeFile(t, path, string(must(json.Marshal(cal))))
			inTheWay := blocked(a.Layout)
			if err := os.RemoveAll(inTheWay); err != nil {
				t.Fatal(err)
			}
			writeFile(t, inTheWay, "in the way")
			a = asIfBefore(t, a, streamsRememberInTheirLogs)
			a.graph.savedAtStop()
			if b, _ := os.ReadFile(path); !bytes.Contains(b, []byte(`"cursor": "c"`)) || a.graph.dataFolder().converted.Load().failed == nil && len(a.Layout.leftUnconverted()) == 0 {
				t.Fatalf("its cursor went, or nothing says it's left: %s", b)
			}
			if a.graph.at(Streams, "cal").(*Stream).unusable() == nil {
				t.Fatal("it's read from the start")
			}

			if err := os.Remove(inTheWay); err != nil {
				t.Fatal(err)
			}
			a = a.reloaded(t)
			if p := a.graph.at(Streams, "cal").(*Stream).unusable(); p != nil || a.graph.streamLog("cal").Cursor() != "c" || len(a.Layout.leftUnconverted()) != 0 {
				t.Fatalf("once it could: %+v, reads from %q", p, a.graph.streamLog("cal").Cursor())
			}
		})
	}
}

func TestAStreamsCursorMovesToItsLogThoughAnEarlierStepStopsTheUpgrade(t *testing.T) {
	a := testApp(t)
	path := a.Layout.StateOf("stream:cal")
	writeFile(t, path, `{"paused": {}, "read": {"cursor": "c"}}`)
	if err := os.Remove(a.Layout.Migrated()); err != nil {
		t.Fatal(err)
	}
	if err := a.Layout.migrate(&failingSecrets{Store: a.Plugins.Secrets, failing: true}, nil); err == nil {
		t.Fatal("nothing stopped it")
	}
	log := ok(streams.OpenLog(a.Layout.StreamLog("cal")))(t)
	if saved := must(atomicfile.ReadStates(path)); log.Cursor() != "c" || saved["read"] != nil || saved["paused"] == nil {
		t.Fatalf("reads from %q, saved %s", log.Cursor(), saved)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func TestAPromptThatNamedTheNotifyServerStaysTrustedAndNeedsTheNotifyTool(t *testing.T) {
	a := testApp(t)
	outcome := "autonomator.outcome:\n  done: Told.\n  nothingToDo: []\n"
	writePrompt(t, a, "standup", "autonomator.servers: [notify]\ntools: [notify_me]\n"+outcome)
	writePrompt(t, a, "digest", "autonomator.servers:\n  - notes\n  - 'notify'  # tells me\ntools: [list_notes, notify/notify_me]\n"+outcome+"  writes: [notify/notify_me]\n")
	writePrompt(t, a, "quiet", "autonomator.servers: [notes]\ntools: [list_notes]\n"+outcome)
	if err := a.graph.save(); err != nil {
		t.Fatal(err)
	}
	step := slices.IndexFunc(migrations, func(m migration) bool {
		return reflect.ValueOf(m).Pointer() == reflect.ValueOf(notifyTheAppsOwn).Pointer()
	})
	writeFile(t, a.Layout.Migrated(), strconv.Itoa(step))
	a = a.reloaded(t)
	for name, want := range map[string]string{
		"standup": "autonomator.servers: []\ntools: [notify_me]\n" + outcome,
		"digest":  "autonomator.servers:\n  - notes\ntools: [list_notes, notify_me]\n" + outcome + "  writes: [notify_me]\n",
		"quiet":   "autonomator.servers: [notes]\ntools: [list_notes]\n" + outcome,
	} {
		if b, _ := os.ReadFile(promptPath(a.Layout, name, "")); string(b) != listingProviders("---\n"+want+"---\nGo.") {
			t.Errorf("%s:\n%s", name, b)
		}
		n, err := a.graph.automationNamed(name)
		if err != nil {
			t.Fatal(err)
		}
		if r := reviewOf(n); !r.Trusted {
			t.Errorf("%s isn't trusted: %s", name, r.Why)
		}
		below := map[string]bool{}
		for _, b := range nodesBelow(n) {
			below[b.Key()] = true
		}
		if below["plugin:notify"] || below[(&notifyTool{}).Key()] != (name != "quiet") {
			t.Errorf("%s needs %v", name, below)
		}
	}
	if _, ok := made(a.graph, &Plugin{name: formerNotifyServer}); ok || len(a.Layout.leftUnconverted()) != 0 {
		t.Fatalf("the notify plugin is still held, or something was left: %q", a.Layout.leftUnconverted())
	}
}

func TestTheConfigsRemotesBecomeFiles(t *testing.T) {
	a := testApp(t)
	at := func(name string) string { return remote.Path(a.Layout.Remotes(), name) }
	writeFile(t, a.Layout.Config(), `settings:
  history.retention-days: 7
remotes:
  # in the cupboard
  nas: &nas
    destination: me@nas
    command: ~/bin/autono
  pi: *nas
  # mistyped
  Bad:
    destination: h
  same:
    destination: same
  other:
    destination: other
`)
	writeFile(t, at("same"), "destination: same\n")
	writeFile(t, at("other"), "destination: another\n")
	for _, former := range []string{"nas.json", "nas.notifications.json"} {
		writeFile(t, filepath.Join(a.Layout.Remotes(), former), `{"name":"nas","count":1}`)
	}
	a = a.asIfEarlier(t)
	if got := mustRead(t, at("nas")); got != "# in the cupboard\ndestination: me@nas\ncommand: ~/bin/autono\n" {
		t.Errorf("nas: %q", got)
	}
	want := map[string]remote.Address{"nas": {Destination: "me@nas", Command: "~/bin/autono"}, "pi": {Destination: "me@nas", Command: "~/bin/autono"},
		"same": {Destination: "same", Command: "autono"}, "other": {Destination: "another", Command: "autono"}}
	got := map[string]remote.Address{}
	for _, r := range ok(asked(a).Remotes())(t) {
		got[r.Name] = ok(addressOf(r))(t)
	}
	if !maps.Equal(got, want) {
		t.Errorf("%+v", got)
	}
	if config := mustRead(t, a.Layout.Config()); config != "settings:\n    history.retention-days: 7\nremotes:\n    # mistyped\n    Bad:\n        destination: h\n    other:\n        destination: other\n" {
		t.Errorf("%s", config)
	}
	if left := a.Layout.leftUnconverted(); len(left) != 2 || !strings.Contains(left[0], "Bad") || !strings.Contains(left[1], "remotes/other.yaml is already there") || a.Settings().Int("history.retention-days") != 7 {
		t.Errorf("left %q, the settings %d", left, a.Settings().Int("history.retention-days"))
	}
	writeFile(t, a.Layout.Config(), "settings:\n    history.retention-days: 7\nremotes:\n    other:\n        destination: another\n")
	restarted(a)
	if left, config := a.Layout.leftUnconverted(), mustRead(t, a.Layout.Config()); len(left) != 0 || strings.Contains(config, "remotes") {
		t.Errorf("mended: left %q, %s", left, config)
	}
}

func TestADaemonThatRefusesANewerVersionsDataStartsAgainOnceItCanUseIt(t *testing.T) {
	a := testApp(t)
	converted := mustRead(t, a.Layout.Migrated())
	writeFile(t, a.Layout.Migrated(), "1000")
	ctx, stop := context.WithCancel(context.Background())
	d := refusing(ctx, a)
	t.Cleanup(func() { stop(); d.live.loop.Close() })
	if err := d.refuses(); err == nil || !strings.Contains(err.Error(), "converted by a newer version") {
		t.Fatalf("a newer version's data: %v", err)
	}
	writeFile(t, a.Layout.Migrated(), converted)
	if err := d.keepRefusing(ctx); !errors.Is(err, errNoLongerRefuses) {
		t.Fatalf("once it's this version's again, it stops with %v, so nothing would start it again", err)
	}
}

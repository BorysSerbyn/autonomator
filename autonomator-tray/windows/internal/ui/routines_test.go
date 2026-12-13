package ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

func noon() time.Time { return time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC) }

func statusFrom(t *testing.T, file string) *contract.RunStatus {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", file))
	if err != nil {
		t.Fatal(err)
	}
	var s contract.RunStatus
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return &s
}

var listReplies = map[string]string{
	"routines list --json": "@routines.json",
	"hooks list --json":    "@hooks.json",
	"streams list --json":  "@streams.json",
	"paths --json":         "@paths.json",
}

func TestRoutinesListsEachRoutine(t *testing.T) {
	f := newFakeCLI(t, listReplies)
	var opened []string
	r := NewRoutines(f.CLI, window(t), now, RoutinesSection, func(n string) { opened = append(opened, n) },
		func(n string) { opened = append(opened, "review "+n) }, func(n string) { opened = append(opened, "stream "+n) })
	r.now = noon
	r.Load()
	r.Update(statusFrom(t, "status-routines.json"))
	c := r.Content()
	mustShow(t, c, "Routines", "1 routine needs you", "standup", "At 09:20, Monday through Friday", "Last run Today at",
		"success", "Next: Monday 09:20", "digest", "No schedule", "digest can't be scheduled")
	for _, gone := range []string{"brief", "open-meet", "Streams", "Not responding", "prompt"} {
		mustNotShow(t, c, gone)
	}
	if f.count("streams list --json") != 0 || f.count("hooks list --json") != 0 {
		t.Error("the Routines list read the hooks or the streams")
	}
	rows := all[*linkRow](c)
	if len(rows) != 2 {
		t.Fatalf("%d rows", len(rows))
	}
	test.Tap(rows[1])
	if len(buttons(c, "Turn On…")) != 1 {
		t.Fatal("Turn On… isn't on the one that needs it, and only there")
	}
	test.Tap(button(t, c, "Turn On…"))
	if r.turning["/digest"].dialog != nil {
		t.Fatal("the list opened a review in place")
	}
	if len(buttons(c, "Setup")) != 0 || len(buttons(c, "Settings")) != 0 {
		t.Fatal("the Routines list has Setup or Settings buttons: they're the sidebar's")
	}
	if strings.Join(opened, ",") != "digest,review digest" {
		t.Fatalf("opened %q", opened)
	}
}

func TestHooksListEachHookAndStream(t *testing.T) {
	f := newFakeCLI(t, listReplies)
	var opened []string
	r := NewRoutines(f.CLI, window(t), now, HooksSection, func(n string) { opened = append(opened, n) },
		func(n string) { opened = append(opened, "review "+n) }, func(n string) { opened = append(opened, "stream "+n) })
	r.now = noon
	r.Load()
	r.Update(statusFrom(t, "status-routines.json"))
	c := r.Content()
	mustShow(t, c, "Hooks", "Prompts and programs run when something happens, instead of on a schedule.",
		"brief", "Prompt", "When A meeting starts (from cal)", "Paused",
		"open-meet", "Program", "When any event (from cal)", "Waiting for events",
		"Streams", "cal", "Polls every 30s", "Heard by brief, open-meet",
		"inbox", "Runs live", "Not trusted (not trusted yet)", "No hook listens", "acme-auto guide hooks")
	for _, gone := range []string{"standup", "digest"} {
		mustNotShow(t, c, gone)
	}
	rows := all[*linkRow](c)
	if len(rows) != 4 {
		t.Fatalf("%d rows", len(rows))
	}
	test.Tap(rows[1])
	test.Tap(rows[3])
	test.Tap(button(t, c, "Turn On…"))
	if strings.Join(opened, ",") != "open-meet,stream inbox,review brief" {
		t.Fatalf("opened %q", opened)
	}
}

func TestATrustedRowTurnsOnInPlaceUnlessSomethingElseGetsTrusted(t *testing.T) {
	for _, c := range []struct {
		name       string
		trusted    bool
		trustedToo bool
		inPlace    bool
	}{{"trusted", true, false, true}, {"untrusted", false, false, false}, {"its stream untrusted", true, true, false}} {
		t.Run(c.name, func(t *testing.T) {
			v := listView(t, "digest")
			v.Trusted = c.trusted
			v.Dependencies = []contract.DependencyRow{{Name: "cal", Called: "stream", By: []string{"it"}, TrustedToo: c.trustedToo}}
			v.Actions = swapped(v.Actions, "turn-on", contract.Action{Name: "turn-on", Label: "Turn On",
				Command: []string{"routines", "trust", "digest", "--yes", "--resume"}})
			f := newFakeCLI(t, map[string]string{"routines list --json": "[" + marshalled(t, v) + "]",
				"routines trust digest --yes --resume --json": "{}"})
			var reviewed []string
			r := NewRoutines(f.CLI, window(t), now, RoutinesSection, func(string) {}, func(n string) { reviewed = append(reviewed, n) },
				func(string) {})
			r.Load()
			test.Tap(button(t, r.Content(), "Turn On"))
			turned := f.count("routines trust digest --yes --resume --json") == 1
			if turned != c.inPlace || (len(reviewed) == 1) == c.inPlace {
				t.Fatalf("turned on in place: %v; sent to its review: %q", turned, reviewed)
			}
		})
	}
}

func listView(t *testing.T, name string) contract.HookView {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "routines.json"))
	if err != nil {
		t.Fatal(err)
	}
	var list []contract.HookView
	if err := json.Unmarshal(b, &list); err != nil {
		t.Fatal(err)
	}
	for _, v := range list {
		if v.Name == name {
			return v
		}
	}
	t.Fatalf("no %s", name)
	return contract.HookView{}
}

func TestRoutinesSayWhatWentWrong(t *testing.T) {
	f := newFakeCLI(t, map[string]string{"routines list --json": "!the routines folder can't be read", "paths --json": "@paths.json"})
	r := NewRoutines(f.CLI, window(t), now, RoutinesSection, func(string) {}, func(string) {}, func(string) {})
	r.Load()
	mustShow(t, r.Content(), "Couldn't read the routines", "the routines folder can't be read")
	f2 := newFakeCLI(t, map[string]string{"routines list --json": "[]", "paths --json": "@paths.json"})
	r2 := NewRoutines(f2.CLI, window(t), now, RoutinesSection, func(string) {}, func(string) {}, func(string) {})
	r2.Load()
	mustShow(t, r2.Content(), "No routines installed.")
	f3 := newFakeCLI(t, map[string]string{"hooks list --json": "[]", "streams list --json": "[]", "paths --json": "@paths.json"})
	r3 := NewRoutines(f3.CLI, window(t), now, HooksSection, func(string) {}, func(string) {}, func(string) {})
	r3.Load()
	mustShow(t, r3.Content(), "No hooks.", "No streams.")
}

var standupReplies = map[string]string{
	"routines show standup --json":               "@routine-standup.json",
	"settings list --routine standup --json":     "@routine-settings-standup.json",
	"runs standup --limit 50 --json":             "@runs-standup.json",
	"runs show standup/2026-11-21T092001 --json": "@run-standup.json",
	"memory list --routine standup --json":       "@memories-standup.json",
	"routines trust standup --check --json":      "@trust-standup.json",
}

func newRoutineFor(t *testing.T, name string, replies map[string]string) (*Routine, *fakeCLI, *bool) {
	t.Helper()
	f := newFakeCLI(t, with(replies, map[string]string{"paths --json": "@paths.json"}))
	deleted := false
	r := NewRoutine(f.CLI, window(t), now, RoutinesSection, name, func() { deleted = true }, func(string) {})
	r.now = noon
	r.confirm = func(_, _, _ string, yes func()) { yes() }
	r.Update(statusFrom(t, "status-routines.json"))
	r.Load()
	return r, f, &deleted
}

func TestARoutinesOverviewAndControls(t *testing.T) {
	r, f, deleted := newRoutineFor(t, "standup", standupReplies)
	c := r.Content()
	mustShow(t, c, "standup", "Next: Monday 09:20", "Status", "Last run", "Today at", "success", "schedule",
		"Next run", "Monday", "What it can reach", "Trusted")
	mustNotShow(t, c, "Not trusted")
	mustNotShow(t, c, "When it runs")
	test.Tap(button(t, c, "Run Now"))
	release(r.pending)
	test.Tap(button(t, r.Content(), "Dry Run"))
	test.Tap(button(t, r.Content(), "Pause"))
	release(r.pending)
	test.Tap(button(t, r.Content(), "Delete…"))
	f.mustHaveRun(t, "start standup --json", "start standup --dry-run --json", "routines pause standup --json",
		"routines delete standup --json")
	if !*deleted {
		t.Error("the window didn't close once deleted")
	}
	test.Tap(rowOf(t, r.Content(), "What it can reach"))
	mustShow(t, r.Content(), "Plugins", "slack", "post_message", "Built-in tools", "Read", "/home/me/work")
}

func TestAProblemShowsUnderTheCoresHeadline(t *testing.T) {
	v := viewIn(t, "routine-standup.json")
	v.Problems = []contract.RunStatusProblem{{Text: "its schedule doesn't parse"}}
	v.ProblemsTitle = "Can't schedule"
	r, _, _ := newRoutineFor(t, "standup", with(standupReplies, map[string]string{"routines show standup --json": marshalled(t, v)}))
	mustShow(t, r.Content(), "Can't schedule", "its schedule doesn't parse")
}

func pausedStandup(t *testing.T) string {
	t.Helper()
	v := viewIn(t, "routine-standup.json")
	v.Enabled = false
	v.Actions = swapped(v.Actions, "pause", contract.Action{Name: "turn-on", Label: "Turn On", Command: []string{"routines", "trust", "standup", "--yes", "--resume"}})
	return marshalled(t, v)
}

func TestTurningOnATrustedRoutineIsResuming(t *testing.T) {
	r, f, _ := newRoutineFor(t, "standup", with(standupReplies, map[string]string{
		"routines show standup --json":                 pausedStandup(t),
		"routines trust standup --yes --resume --json": "{}",
	}))
	if len(buttons(r.Content(), "Turn On…")) != 0 {
		t.Fatal("Trust and Turn On… for a routine that's trusted")
	}
	test.Tap(button(t, r.Content(), "Turn On"))
	f.mustHaveRun(t, "routines trust standup --yes --resume --json")
	if r.turnOn.dialog != nil || f.count("routines trust standup --check --json") != 0 {
		t.Fatal("a review for turning on what's trusted")
	}
}

func TestTurningOnWaitsUntilItReadsAsOn(t *testing.T) {
	f := newFakeCLI(t, with(standupReplies, map[string]string{
		"routines show standup --json":                 pausedStandup(t),
		"routines trust standup --yes --resume --json": "{}",
		"routines list --json":                         "[" + pausedStandup(t) + "]",
	}))
	a := &held{}
	r := NewRoutine(f.CLI, window(t), a.async, RoutinesSection, "standup", func() {}, func(string) {})
	r.Load()
	a.drain()
	test.Tap(button(t, r.Content(), "Turn On"))
	f.answer(t, "routines show standup --json", "@routine-standup.json")
	a.next()
	if len(buttons(r.Content(), "Turn On")) != 0 || !button(t, r.Content(), "Turning On…").Disabled() {
		t.Fatal("its screen shows Turn On again before it reads as on")
	}
	a.drain()
	if len(buttons(r.Content(), "Pause")) != 1 || r.pending.busy() {
		t.Fatal("its screen doesn't show it on once read")
	}

}

func TestAClickOutlivesAHeartbeat(t *testing.T) {
	r, f, _ := newRoutineFor(t, "standup", with(standupReplies, map[string]string{
		"routines show standup --json":                 pausedStandup(t),
		"routines trust standup --yes --resume --json": "{}",
	}))
	pressed := button(t, r.Content(), "Turn On")
	beat := statusFrom(t, "status-routines.json")
	later := beat.ValidUntil.Add(time.Minute)
	beat.ValidUntil = &later
	r.Update(beat)
	if released := button(t, r.Content(), "Turn On"); released != pressed {
		t.Fatal("a heartbeat made the window's buttons anew")
	}
	test.Tap(pressed)
	f.mustHaveRun(t, "routines trust standup --yes --resume --json")
}

func TestARoutinesRuns(t *testing.T) {
	r, f, _ := newRoutineFor(t, "standup", standupReplies)
	r.ShowTab(RunsTab)
	c := r.Content()
	mustShow(t, c, "2 runs", "2 tool calls", "$0.04", "Slack said: not_in_channel", "Posted the standup to #team.",
		"done", "Posted in #team at 09:21", "3 tool calls, 1 write", "1200 in · 340 out · 800 cached · api")
	mustNotShow(t, c, "channel: #team")
	test.Tap(rowOf(t, c, "3 tool calls, 1 write"))
	c = r.Content()
	mustShow(t, c, "post_message", "channel: #team", "→ 3 messages, the latest at 09:02", "Clipped: 31 bytes of 9 KiB kept.",
		"→ posted ts=1732", "report_outcome")
	test.Tap(button(t, c, "Open Report"))
	f.mustHaveRun(t, "runs show standup/2026-11-21T092001 --open")
	test.Tap(rowOf(t, r.Content(), "Today at"))
	mustNotShow(t, r.Content(), "Posted the standup")
	r.ShowTab(OverviewTab)
	test.Tap(button(t, r.Content(), "Show Run"))
	mustShow(t, r.Content(), "Posted the standup")
}

var backupReplies = map[string]string{
	"routines show backup --json":               "@routine-backup.json",
	"routines trust backup --check --json":      "@trust-backup.json",
	"settings list --routine backup --json":     "[]",
	"runs backup --limit 50 --json":             "@runs-backup.json",
	"runs show backup/2026-11-21T090000 --json": "@run-backup.json",
}

func TestAProgramsWindow(t *testing.T) {
	r, f, _ := newRoutineFor(t, "backup", backupReplies)
	test.Tap(rowOf(t, r.Content(), "What it runs"))
	c := r.Content()
	mustShow(t, c, "Executable", "/home/me/.config/acme/routines/backup/backup", "SHA-256 9f86d081884c…",
		"Writes: a dry run passes it --dry-run", "api-token", "as $API_TOKEN", "Not stored", "--quiet")
	mustNotShow(t, c, "Memories")
	mustNotShow(t, c, "Plugins")
	test.Tap(button(t, c, "Copy"))
	if got := fyne.CurrentApp().Clipboard().Content(); got != "9f86d081884c7d65" {
		t.Errorf("copied %q", got)
	}
	test.Tap(button(t, r.Content(), "Sign In…"))
	f.mustHaveRun(t, "auth login backup --browser")
	if f.count("routines show backup --json") < 2 || f.count("routines trust backup --check --json") < 2 {
		t.Error("what's stored wasn't read again after signing in")
	}
	var asked string
	r.confirm = func(_, message, _ string, _ func()) { asked = message }
	test.Tap(button(t, r.Content(), "Delete…"))
	if asked != "Its folder, settings, trust, secrets and memories are deleted; its run history and data folder are kept." {
		t.Errorf("asked %q", asked)
	}
	if f.count("memory list --routine backup --json") != 0 {
		t.Error("asked for a program's memories")
	}
	r.ShowTab(SettingsTab)
	mustShow(t, r.Content(), "Program file")
}

func runningStandup(t *testing.T) string {
	t.Helper()
	v := viewIn(t, "routine-standup.json")
	v.Running, v.LastRun.Outcome = true, "running"
	v.Actions = append(v.Actions, contract.Action{Name: "stop", Label: "Stop", Command: []string{"stop", "standup"}})
	return marshalled(t, v)
}

func TestRunNowWaitsForTheRunToShow(t *testing.T) {
	r, f, _ := newRoutineFor(t, "standup", standupReplies)
	test.Tap(button(t, r.Content(), "Run Now"))
	f.mustHaveRun(t, "start standup --json")
	c := r.Content()
	if b := button(t, c, "Starting…"); !b.Disabled() || !button(t, c, "Dry Run").Disabled() || !button(t, c, "Pause").Disabled() {
		t.Fatal("Run Now isn't Starting…, or a control can be tapped meanwhile")
	}
	r.Update(statusFrom(t, "status-routines.json"))
	if len(buttons(r.Content(), "Starting…")) != 1 {
		t.Fatal("it let go before the run showed")
	}
	f.answer(t, "routines show standup --json", runningStandup(t))
	running := statusFrom(t, "status-routines.json")
	running.Entries[0].LastRun.Outcome = "running"
	r.Update(running)
	c = r.Content()
	if b := button(t, c, "Stop"); b.Disabled() || len(buttons(c, "Starting…")) != 0 {
		t.Fatal("the run shows, but Stop isn't there to tap")
	}
	test.Tap(button(t, c, "Stop"))
	if !button(t, r.Content(), "Stopping…").Disabled() {
		t.Fatal("Stop isn't Stopping…")
	}
	f.answer(t, "routines show standup --json", "@routine-standup.json")
	r.Update(statusFrom(t, "status-routines.json"))
	if b := button(t, r.Content(), "Run Now"); b.Disabled() {
		t.Fatal("stopped, but Run Now can't be tapped")
	}
}

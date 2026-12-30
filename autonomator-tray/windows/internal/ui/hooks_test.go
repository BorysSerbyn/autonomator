package ui

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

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

func rowsFrom(t *testing.T, file string) []contract.HookView {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", file))
	if err != nil {
		t.Fatal(err)
	}
	var rows []contract.HookView
	if err := json.Unmarshal(b, &rows); err != nil {
		t.Fatal(err)
	}
	return rows
}

func shows(line string) Follow {
	return func(_ context.Context, on func([]byte), _ ...string) func([]byte) {
		on([]byte(line))
		return nil
	}
}

func streamsFrom(t *testing.T, file string) Follow {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", file))
	if err != nil {
		t.Fatal(err)
	}
	return shows(string(b))
}

func TestTheListShowsEachAutomationAndStream(t *testing.T) {
	var opened []string
	r := NewHooks(newFakeCLI(t, nil).CLI, window(t), now, streamsFrom(t, "streams.json"), nil, func(n string) { opened = append(opened, n) },
		func(n string) { opened = append(opened, "review "+n) }, func(n string) { opened = append(opened, "stream "+n) })
	r.now = noon
	r.UpdateWords(appWords(t))
	r.Load()
	r.Update(statusFrom(t, "status-routines.json"))
	r.UpdateRows(rowsFrom(t, "automations.json"))
	c := r.Content()
	mustShow(t, c, "Automations", "Prompts and programs run on a schedule, or when something happens.", "1 routine needs you",
		"standup", "At 09:20, Monday through Friday", "Last run Today at", "success", "Next: Monday 09:20",
		"digest", "No schedule", "digest can't be scheduled",
		"brief", "Prompt", "When A meeting starts (from cal)", "Paused",
		"open-meet", "Program", "When any event (from cal)", "Waiting for events",
		"Streams", "cal", "Polls every 30s", "Heard by brief, open-meet",
		"inbox", "Runs live", "Paused", "No hook listens", "acme-auto guide automations")
	mustNotShow(t, c, "Not responding")
	if len(all[*widget.Icon](c)) < 4 {
		t.Error("the rows don't show their icons")
	}
	rows := all[*linkRow](c)
	if len(rows) != 6 {
		t.Fatalf("%d rows", len(rows))
	}
	test.Tap(rows[1])
	test.Tap(rows[3])
	test.Tap(rows[5])
	if len(buttons(c, "Turn On…")) != 2 {
		t.Fatal("Turn On… isn't on the ones that need it, and only there")
	}
	test.Tap(buttons(c, "Turn On…")[0])
	if r.turning["/digest"].dialog != nil {
		t.Fatal("the list opened a review in place")
	}
	if len(buttons(c, "Setup")) != 0 || len(buttons(c, "Settings")) != 0 {
		t.Fatal("the list has Setup or Settings buttons: they're the sidebar's")
	}
	if strings.Join(opened, ",") != "digest,open-meet,stream inbox,review digest" {
		t.Fatalf("opened %q", opened)
	}
}

func TestARowTurnsOnInPlaceUnlessTurningOnAsksForAReview(t *testing.T) {
	for _, c := range []struct {
		name    string
		review  bool
		inPlace bool
	}{{"no review", false, true}, {"a review", true, false}} {
		t.Run(c.name, func(t *testing.T) {
			v := listView(t, "digest")
			v.Actions = swapped(v.Actions, "turn-on", contract.Action{Name: "turn-on", Label: "Turn On", Review: c.review,
				Command: []string{"routines", "trust", "digest", "--yes", "--resume"}})
			f := newFakeCLI(t, map[string]string{"routines trust digest --yes --resume --json": "{}"})
			var reviewed []string
			r := NewHooks(f.CLI, window(t), now, shows("[]"), nil, func(string) {}, func(n string) { reviewed = append(reviewed, n) },
				func(string) {})
			r.Load()
			r.UpdateRows([]contract.HookView{v})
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
	b, err := os.ReadFile(filepath.Join("testdata", "automations.json"))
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

func TestTheListSaysWhatWentWrong(t *testing.T) {
	c := newFakeCLI(t, nil).CLI
	r := NewHooks(c, window(t), now, shows(`{"error":"the streams folder can't be read"}`), statusFrom(t, "status-routines.json"), func(string) {}, func(string) {}, func(string) {})
	r.Load()
	mustShow(t, r.Content(), "the streams folder can't be read")
	r2 := NewHooks(c, window(t), now, shows("[]"), statusFrom(t, "status-routines.json"), func(string) {}, func(string) {}, func(string) {})
	r2.UpdateWords(appWords(t))
	r2.Load()
	r2.UpdateRows([]contract.HookView{})
	mustShow(t, r2.Content(), "No automations installed.", "No streams.")
}

var standupReplies = map[string]string{
	"automations show --json -- standup":            "@routine-standup.json",
	"settings list --routine standup --json":        "@routine-settings-standup.json",
	"runs --limit 50 --json -- standup":             "@runs-standup.json",
	"runs show --json -- standup/2026-11-21T092001": "@run-standup.json",
	"memory list --routine standup --json":          "@memories-standup.json",
	"routines trust standup --check --json":         "@trust-standup.json",
}

func newRoutineFor(t *testing.T, name string, replies map[string]string) (*Hook, *fakeCLI, *bool) {
	t.Helper()
	f := newFakeCLI(t, replies)
	deleted := false
	r := NewHook(f.CLI, window(t), now, name, func() { deleted = true }, func(string) {}, func() {})
	r.now = noon
	r.confirm = func(_, _, _ string, yes func()) { yes() }
	r.Update(statusFrom(t, "status-routines.json"))
	r.UpdateRows(rowsFrom(t, "automations.json"))
	r.Load()
	return r, f, &deleted
}

func TestARoutinesOverviewAndControls(t *testing.T) {
	r, f, deleted := newRoutineFor(t, "standup", standupReplies)
	c := r.Content()
	mustShow(t, c, "standup", "Next: Monday 09:20", "Status", "Last run", "Today at", "success", "schedule",
		"Next run", "23 Nov 2026 at 09:20", "What it can reach", "Trusted")
	mustNotShow(t, c, "Not trusted")
	mustNotShow(t, c, "When it runs")
	test.Tap(button(t, c, "Run Now"))
	tapMenuItem(t, r.win, r.Content(), "Dry Run")
	tapMenuItem(t, r.win, r.Content(), "Run with Instructions…")
	all[*widget.Entry](shownDialog(r.win))[0].SetText("Only #eng today")
	test.Tap(button(t, shownDialog(r.win), "Run"))
	test.Tap(button(t, r.Content(), "Pause"))
	test.Tap(button(t, r.Content(), "Delete…"))
	f.mustHaveRun(t, "start standup --json", "start standup --dry-run --json", "start standup --extra Only #eng today --json",
		"routines pause standup --json",
		"routines delete standup --json")
	if !*deleted {
		t.Error("the window didn't close once deleted")
	}
	test.Tap(rowOf(t, r.Content(), "What it can reach"))
	mustShow(t, r.Content(), "Servers", "slack", "post_message", "Built-in tools", "Read", "/home/me/work")
}

func TestAProblemShowsUnderTheCoresHeadline(t *testing.T) {
	v := viewIn(t, "routine-standup.json")
	v.Problems = []contract.RunStatusReason{{Text: "its schedule doesn't parse", Health: "error"}}
	r, _, _ := newRoutineFor(t, "standup", with(standupReplies, map[string]string{"automations show --json -- standup": marshalled(t, v)}))
	mustShow(t, r.Content(), "Problems", "its schedule doesn't parse")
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
		"automations show --json -- standup":           pausedStandup(t),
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
		"automations show --json -- standup":           pausedStandup(t),
		"routines trust standup --yes --resume --json": "{}",
		"automations list --json":                      "[" + pausedStandup(t) + "]",
	}))
	a := &held{}
	r := NewHook(f.CLI, window(t), a.async, "standup", func() {}, func(string) {}, func() {})
	r.Load()
	a.drain()
	test.Tap(button(t, r.Content(), "Turn On"))
	f.answer(t, "automations show --json -- standup", "@routine-standup.json")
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
		"automations show --json -- standup":           pausedStandup(t),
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
	f.mustHaveRun(t, "runs show --open --json -- standup/2026-11-21T092001")
	test.Tap(rowOf(t, r.Content(), "Today at"))
	mustNotShow(t, r.Content(), "Posted the standup")
	r.ShowTab(OverviewTab)
	test.Tap(button(t, r.Content(), "Show Run"))
	mustShow(t, r.Content(), "Posted the standup")
}

func TestWhatsClosedWhileItsReadStaysClosed(t *testing.T) {
	r, _, _ := newRoutineFor(t, "standup", standupReplies)
	r.ShowTab(RunsTab)
	reads, patience := &held{}, &clock{}
	h := r.history
	h.async, h.after = reads.async, patience.after
	delete(h.entries, "standup/2026-11-21T092001")
	run := func() { test.Tap(rowOf(t, r.Content(), "Today at")) }
	run()
	run()
	if spinning(r.Content()) {
		t.Fatal("a run says that it's read at once")
	}
	patience.pass()
	if !spinning(r.Content()) {
		t.Fatal("a slow run doesn't say that it's read")
	}
	run()
	reads.drain()
	patience.pass()
	mustNotShow(t, r.Content(), "Posted in #team at 09:21")
	run()
	mustShow(t, r.Content(), "Posted in #team at 09:21")
}

var backupReplies = map[string]string{
	"automations show --json -- backup":            "@routine-backup.json",
	"routines trust backup --check --json":         "@trust-backup.json",
	"settings list --routine backup --json":        "[]",
	"runs --limit 50 --json -- backup":             "@runs-backup.json",
	"runs show --json -- backup/2026-11-21T090000": "@run-backup.json",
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
	if f.count("automations show --json -- backup") < 2 || f.count("routines trust backup --check --json") < 2 {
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

func TestRunNowStaysStartingUntilItsScreenIsReadAgain(t *testing.T) {
	f := newFakeCLI(t, standupReplies)
	a := &held{}
	r := NewHook(f.CLI, window(t), a.async, "standup", func() {}, func(string) {}, func() {})
	r.now = noon
	r.Update(statusFrom(t, "status-routines.json"))
	r.UpdateRows(rowsFrom(t, "automations.json"))
	r.Load()
	a.drain()
	test.Tap(button(t, r.Content(), "Run Now"))
	c := r.Content()
	if b := button(t, c, "Starting…"); !b.Disabled() || !menuArrow(t, c).Disabled() || !button(t, c, "Pause").Disabled() {
		t.Fatal("Run Now isn't Starting…, or a control can be tapped meanwhile")
	}
	f.answer(t, "automations show --json -- standup", runningStandup(t))
	a.next()
	if len(buttons(r.Content(), "Starting…")) != 1 {
		t.Fatal("it let go before its screen was read again")
	}
	a.drain()
	c = r.Content()
	if b := button(t, c, "Stop"); b.Disabled() || len(buttons(c, "Starting…")) != 0 {
		t.Fatal("the run shows, but Stop isn't there to tap")
	}
}

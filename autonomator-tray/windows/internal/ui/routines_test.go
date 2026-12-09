package ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
)

// noon is the tests' now: the testdata's runs are this morning's.
func noon() time.Time { return time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC) }

// statusFrom is a run status from testdata.
func statusFrom(t *testing.T, file string) *cli.RunStatus {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", file))
	if err != nil {
		t.Fatal(err)
	}
	var s cli.RunStatus
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return &s
}

// Every routine with its health, schedule in words, last run and summary;
// a row opens its routine; Setup and Settings are the sidebar's, not here.
func TestRoutinesListsEachRoutine(t *testing.T) {
	f := newFakeCLI(t, map[string]string{"routines list --json": "@routines.json"})
	var opened []string
	r := NewRoutines(f.CLI, now, func(n string) { opened = append(opened, n) }, func(n string) { opened = append(opened, "turn on "+n) })
	r.now = noon
	r.Load()
	r.Update(statusFrom(t, "status-routines.json"))
	c := r.Content()
	mustShow(t, c, "Routines", "1 routine needs you", "standup", "At 09:20, Monday through Friday", "Last run Today at",
		"success", "Next: Monday 09:20", "digest", "No schedule", "digest can't be scheduled")
	mustNotShow(t, c, "Not responding")
	rows := all[*linkRow](c)
	if len(rows) != 2 {
		t.Fatalf("%d rows", len(rows))
	}
	test.Tap(rows[1])
	// One that needs turning on has Turn On…: its window, on its review.
	if len(buttons(c, "Turn On…")) != 1 {
		t.Fatal("no Turn On… for the routine that needs it, or one for a routine that's on")
	}
	test.Tap(button(t, c, "Turn On…"))
	if len(buttons(c, "Setup")) != 0 || len(buttons(c, "Settings")) != 0 {
		t.Fatal("the Routines list has Setup or Settings buttons: they're the sidebar's")
	}
	if strings.Join(opened, ",") != "digest,turn on digest" {
		t.Fatalf("opened %q", opened)
	}
}

// The list is read again when what the routines are changes in run status
// (a run ended), not on every status; no status is not responding.
func TestRoutinesFollowRunStatus(t *testing.T) {
	f := newFakeCLI(t, map[string]string{"routines list --json": "@routines.json"})
	r := NewRoutines(f.CLI, now, func(string) {}, func(string) {})
	r.now = noon
	r.Load()
	mustShow(t, r.Content(), "Not responding")
	s := statusFrom(t, "status-routines.json")
	r.Update(s)
	r.Update(statusFrom(t, "status-routines.json")) // a heartbeat
	if n := f.count("routines list --json"); n != 2 {
		t.Fatalf("read %d times", n)
	}
	s2 := statusFrom(t, "status-routines.json")
	s2.Routines[0].LastRun.Outcome = "running"
	r.Update(s2)
	if n := f.count("routines list --json"); n != 3 {
		t.Fatalf("read %d times", n)
	}
	mustShow(t, r.Content(), "running")
}

func TestRoutinesSayWhatWentWrong(t *testing.T) {
	f := newFakeCLI(t, map[string]string{"routines list --json": "!the routines folder can't be read"})
	r := NewRoutines(f.CLI, now, func(string) {}, func(string) {})
	r.Load()
	mustShow(t, r.Content(), "Couldn't read the routines", "the routines folder can't be read")
	f2 := newFakeCLI(t, map[string]string{"routines list --json": "[]"})
	r2 := NewRoutines(f2.CLI, now, func(string) {}, func(string) {})
	r2.Load()
	mustShow(t, r2.Content(), "No routines installed.")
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
	f := newFakeCLI(t, replies)
	deleted := false
	r := NewRoutine(f.CLI, window(t), now, name, func() { deleted = true })
	r.now = noon
	r.confirm = func(_, _, _ string, yes func()) { yes() }
	r.Update(statusFrom(t, "status-routines.json"))
	r.Load()
	return r, f, &deleted
}

// A trusted, enabled routine: its status, schedule and what it can reach;
// Run Now, Dry Run, Pause and Delete… run their commands.
func TestARoutinesOverviewAndControls(t *testing.T) {
	r, f, deleted := newRoutineFor(t, "standup", standupReplies)
	c := r.Content()
	mustShow(t, c, "standup", "Next: Monday 09:20", "Status", "Last run", "Today at", "success", "schedule",
		"Next run", "Monday", "What it can reach", "Trusted")
	mustNotShow(t, c, "Not trusted")
	// Each waits for its state, which these replies never show: let each
	// go before the next, as its timeout would.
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
	// What it can reach opens to its servers and tools.
	test.Tap(rowOf(t, r.Content(), "What it can reach"))
	mustShow(t, r.Content(), "Servers", "slack", "post_message", "Built-in tools", "Read", "/home/me/work")
}

// While it runs (or waits), Stop replaces Run Now; a control that fails
// says why in the core's words.
func TestStoppingARunAndErrors(t *testing.T) {
	replies := map[string]string{"stop standup --json": "!standup isn't running"}
	for k, v := range standupReplies {
		replies[k] = v
	}
	r, f, _ := newRoutineFor(t, "standup", replies)
	s := statusFrom(t, "status-routines.json")
	s.Routines[0].LastRun.Outcome = "queued"
	r.Update(s)
	if len(buttons(r.Content(), "Run Now")) != 0 {
		t.Fatal("Run Now while it waits its turn")
	}
	test.Tap(button(t, r.Content(), "Stop"))
	f.mustHaveRun(t, "stop standup --json")
	mustShow(t, r.Content(), "standup isn't running")
}

// Not on: the banner and the header say so, each with Turn On…, which
// opens the one review; its one confirm trusts it and turns it on.
func TestTurningOnARoutine(t *testing.T) {
	r, f, _ := newRoutineFor(t, "digest", map[string]string{
		"routines show digest --json":           "@routine-digest.json",
		"routines trust digest --check --json":  "@trust-digest.json",
		"settings list --routine digest --json": "[]",
		"runs digest --limit 50 --json":         `{"runs":[]}`,
		"memory list --routine digest --json":   "[]",
	})
	c := r.Content()
	mustShow(t, c, "Can't schedule", "Never", "None")
	if len(buttons(c, "Turn On…")) != 1 || len(buttons(c, "Pause")) != 0 || len(buttons(c, "Resume")) != 0 {
		t.Fatal("not one action, Turn On…, for a routine that's off")
	}
	r.ShowTab(RunsTab)
	mustShow(t, r.Content(), "It hasn't run yet.")
	test.Tap(button(t, r.Content(), "Turn On…"))
	mustShow(t, review(t, r.turnOn), "Turn on digest", "Details")
	test.Tap(rowOf(t, review(t, r.turnOn), "Details"))
	mustShow(t, review(t, r.turnOn), "notify_me", "Tinted tools write")
	f.answer(t, "routines show digest --json", turnedOn(t, "routine-digest.json"))
	test.Tap(button(t, review(t, r.turnOn), "Trust and Turn On"))
	f.mustHaveRun(t, "routines trust digest --check --json", "routines trust digest --yes --resume --json")
	if r.turnOn.dialog != nil {
		t.Fatal("the review stayed open once it was on")
	}
	if len(buttons(r.Content(), "Pause")) != 1 || r.pending.busy() {
		t.Error("it wasn't read again once on")
	}
}

// Every button says why it failed, where it is: a review that can't be
// read (with Try Again), and a confirm the core refused.
func TestTurningOnSaysWhyItCouldnt(t *testing.T) {
	r, f, _ := newRoutineFor(t, "digest", map[string]string{
		"routines show digest --json":                 "@routine-digest.json",
		"routines trust digest --check --json":        "!notify: it needs a sign-in",
		"routines trust digest --yes --resume --json": "!the config file is locked",
		"settings list --routine digest --json":       "[]",
		"runs digest --limit 50 --json":               `{"runs":[]}`,
		"memory list --routine digest --json":         "[]",
	})
	test.Tap(button(t, r.Content(), "Turn On…"))
	mustShow(t, review(t, r.turnOn), "notify: it needs a sign-in")
	if b := button(t, review(t, r.turnOn), "Trust and Turn On"); !b.Disabled() {
		t.Error("confirm enabled with no review")
	}
	test.Tap(button(t, review(t, r.turnOn), "Try Again"))
	if f.count("routines trust digest --check --json") != 2 {
		t.Error("Try Again didn't read the review again")
	}
	// A review that reads, then a confirm the core refuses: why, in the review.
	r.turnOn.review = &cli.TrustOutput{Routine: "digest", Trusted: true}
	r.turnOn.update()
	test.Tap(button(t, review(t, r.turnOn), "Turn On"))
	mustShow(t, review(t, r.turnOn), "the config file is locked", "Turn on digest")
}

// pausedStandup is standup paused on purpose: trusted, so turning it on is
// only resuming.
func pausedStandup(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "routine-standup.json"))
	if err != nil {
		t.Fatal(err)
	}
	var d map[string]any
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	d["enabled"], d["turnOn"], d["actions"] = false, true, []string{"run", "dry-run", "turn-on", "logs", "report", "edit", "delete"}
	b, _ = json.Marshal(d)
	return string(b)
}

// A trusted routine that's paused turns on at once: Turn On, no review, and
// no dialog over the window; one the core refuses opens the review, saying why.
func TestTurningOnATrustedRoutineIsResuming(t *testing.T) {
	r, f, _ := newRoutineFor(t, "standup", with(standupReplies, map[string]string{
		"routines show standup --json":                 pausedStandup(t),
		"routines trust standup --yes --resume --json": "{}",
	}))
	if len(buttons(r.Content(), "Turn On…")) != 0 {
		t.Fatal("Turn On… for a routine that's trusted")
	}
	test.Tap(button(t, r.Content(), "Turn On"))
	f.mustHaveRun(t, "routines trust standup --yes --resume --json")
	if r.turnOn.dialog != nil || f.count("routines trust standup --check --json") != 0 {
		t.Fatal("a review for turning on what's trusted")
	}

	r, _, _ = newRoutineFor(t, "standup", with(standupReplies, map[string]string{
		"routines show standup --json":                 pausedStandup(t),
		"routines trust standup --yes --resume --json": "!the config file is locked",
	}))
	test.Tap(button(t, r.Content(), "Turn On"))
	mustShow(t, review(t, r.turnOn), "the config file is locked")
}

// In the list, a trusted routine's Turn On turns it on there; one with
// something to trust opens its window on its review; a failure shows above.
func TestTheListTurnsOnATrustedRoutineAtOnce(t *testing.T) {
	row := func(name string, trusted bool) string {
		return `{"name":"` + name + `","path":"p","servers":[],"tools":[],"enabled":false,"builtinTools":[],"turnOn":true,"actions":["turn-on"],"trusted":` + strconv.FormatBool(trusted) + `}`
	}
	f := newFakeCLI(t, map[string]string{"routines list --json": "[" + row("standup", true) + "," + row("digest", false) + "]",
		"routines trust standup --yes --resume --json": "!the config file is locked"})
	var opened []string
	r := NewRoutines(f.CLI, now, func(string) {}, func(n string) { opened = append(opened, n) })
	r.Load()
	test.Tap(button(t, r.Content(), "Turn On"))
	f.mustHaveRun(t, "routines trust standup --yes --resume --json")
	mustShow(t, r.Content(), "Couldn't turn on standup: the config file is locked")
	test.Tap(button(t, r.Content(), "Turn On…"))
	if strings.Join(opened, ",") != "digest" {
		t.Fatalf("opened %q", opened)
	}
}

func TestTurnedOnElsewhereShowsOnItsScreen(t *testing.T) {
	r, f, _ := newRoutineFor(t, "standup", with(standupReplies, map[string]string{"routines show standup --json": pausedStandup(t)}))
	paused := statusFrom(t, "status-routines.json")
	paused.Routines[0].Enabled = false
	r.Update(paused)
	if len(buttons(r.Content(), "Turn On")) != 1 {
		t.Fatal("no Turn On while it's paused")
	}
	f.answer(t, "routines show standup --json", "@routine-standup.json")
	r.Update(statusFrom(t, "status-routines.json"))
	if len(buttons(r.Content(), "Turn On")) != 0 || len(buttons(r.Content(), "Pause")) != 1 {
		t.Fatal("its screen still offers Turn On once run status says it's on")
	}
}

func TestTurningOnWaitsUntilItReadsAsOn(t *testing.T) {
	f := newFakeCLI(t, with(standupReplies, map[string]string{
		"routines show standup --json":                 pausedStandup(t),
		"routines trust standup --yes --resume --json": "{}",
		"routines list --json":                         "[" + pausedStandup(t) + "]",
	}))
	a := &held{}
	r := NewRoutine(f.CLI, window(t), a.async, "standup", func() {})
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

	f.answer(t, "routines show standup --json", pausedStandup(t))
	l := NewRoutines(f.CLI, a.async, func(string) {}, func(string) {})
	l.Load()
	a.drain()
	test.Tap(button(t, l.Content(), "Turn On"))
	f.answer(t, "routines list --json", "["+turnedOn(t, "routine-standup.json")+"]")
	a.next()
	if len(buttons(l.Content(), "Turn On")) != 0 || !button(t, l.Content(), "Turning On…").Disabled() {
		t.Fatal("the list shows Turn On again before it reads as on")
	}
	a.drain()
	if len(buttons(l.Content(), "Turning On…")) != 0 || len(buttons(l.Content(), "Turn On")) != 0 {
		t.Fatal("the list doesn't show it on once read")
	}
}

// A status that changes nothing shown (a heartbeat) doesn't make the
// window's buttons anew: a click pressed before it and released after it
// lands on the same button, and turns the routine on.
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

// Opened from the menu or a reason, a routine that needs turning on opens
// on its review; one that's on doesn't.
func TestAWindowOpenedToTurnItOn(t *testing.T) {
	f := newFakeCLI(t, map[string]string{
		"routines show digest --json":          "@routine-digest.json",
		"routines trust digest --check --json": "@trust-digest.json",
	})
	r := NewRoutine(f.CLI, window(t), now, "digest", func() {})
	r.Review()
	r.Load()
	mustShow(t, review(t, r.turnOn), "Turn on digest", "Trust and Turn On")
	r2, _, _ := newRoutineFor(t, "standup", standupReplies)
	r2.Review()
	if r2.turnOn.dialog != nil {
		t.Fatal("a review for a routine that's on")
	}
}

// Runs: newest first, the latest open with its report, final text and
// every tool call; Open Report opens the core's report.
func TestARoutinesRuns(t *testing.T) {
	r, f, _ := newRoutineFor(t, "standup", standupReplies)
	r.ShowTab(RunsTab)
	c := r.Content()
	mustShow(t, c, "2 runs", "2 tool calls", "$0.04", "Slack said: not_in_channel", "Posted the standup to #team.",
		"done", "Posted in #team at 09:21", "3 tool calls, 1 write", "1200 in · 340 out · 800 cached · api")
	// The tool calls are folded until opened: then each with its arguments
	// and what it returned, clipped ones saying so.
	mustNotShow(t, c, "channel: #team")
	test.Tap(rowOf(t, c, "3 tool calls, 1 write"))
	c = r.Content()
	mustShow(t, c, "post_message", "channel: #team", "→ 3 messages, the latest at 09:02", "Clipped: 31 bytes of 9 KiB kept.",
		"→ posted ts=1732", "report_outcome")
	test.Tap(button(t, c, "Open Report"))
	f.mustHaveRun(t, "runs show standup/2026-11-21T092001 --open")
	// Closing it hides what it did.
	test.Tap(rowOf(t, r.Content(), "Today at"))
	mustNotShow(t, r.Content(), "Posted the standup")
	// The overview's Show Run opens it again, in Runs.
	r.ShowTab(OverviewTab)
	test.Tap(button(t, r.Content(), "Show Run"))
	mustShow(t, r.Content(), "Posted the standup")
}

// Memories: listed, added and removed through the core.
func TestARoutinesMemories(t *testing.T) {
	r, f, _ := newRoutineFor(t, "standup", standupReplies)
	r.ShowTab(MemoriesTab)
	mustShow(t, r.Content(), "1 memory", "The team channel is #team.")
	entries := all[*widget.Entry](r.Content())
	if len(entries) != 1 {
		t.Fatalf("%d fields", len(entries))
	}
	test.Type(entries[0], "-Fridays are quiet")
	test.Tap(button(t, r.Content(), "Add"))
	f.mustHaveRun(t, "memory add --routine standup --json -- -Fridays are quiet")
	for _, b := range all[*widget.Button](r.Content()) {
		if b.Text == "" {
			test.Tap(b) // the memory's remove button
			break
		}
	}
	f.mustHaveRun(t, "memory rm m1")
}

// Settings: its own settings as the Settings window's rows, labelled
// without routines.<name>., and its file.
func TestARoutinesSettings(t *testing.T) {
	r, f, _ := newRoutineFor(t, "standup", standupReplies)
	r.ShowTab(SettingsTab)
	c := r.Content()
	mustShow(t, c, "schedule", "timeout", "How long a run may take.", "Routine file", "claude-sonnet-4-5",
		"/home/me/.config/acme/routines/standup.prompt")
	mustNotShow(t, c, "routines.standup.timeout")
	for _, e := range all[*commitEntry](c) {
		if e.Text == "10m" {
			e.SetText("20m")
			e.save()
		}
	}
	f.mustHaveRun(t, "settings set routines.standup.timeout 20m --json")
}

var backupReplies = map[string]string{
	"routines show backup --json":               "@routine-backup.json",
	"routines trust backup --check --json":      "@trust-backup.json",
	"settings list --routine backup --json":     "[]",
	"runs backup --limit 50 --json":             "@runs-backup.json",
	"runs show backup/2026-11-21T090000 --json": "@run-backup.json",
}

// A program's window: no Memories tab or model; what Dry Run does with it,
// by the controls; what it runs, in place of what it can reach, with its
// checksum shortened and copied whole, and Sign In… for a secret that isn't
// stored; its delete says what's kept.
func TestAProgramsWindow(t *testing.T) {
	r, f, _ := newRoutineFor(t, "backup", backupReplies)
	// What it runs opens to its details (read only: Turn On… trusts it).
	test.Tap(rowOf(t, r.Content(), "What it runs"))
	c := r.Content()
	mustShow(t, c, "What it runs", "Executable", "/home/me/.config/acme/programs/backup/backup", "SHA-256 9f86d081884c…",
		"a dry run passes it --dry-run", "api-token", "as $API_TOKEN", "Not stored", "--quiet",
		"Dry Run passes it --dry-run: it's told to change nothing. Like a real run, a dry run needs it trusted.")
	mustNotShow(t, c, "Memories")
	mustNotShow(t, c, "Servers")
	test.Tap(button(t, c, "Copy"))
	if got := fyne.CurrentApp().Clipboard().Content(); got != "9f86d081884c7d65" {
		t.Errorf("copied %q", got)
	}
	test.Tap(button(t, r.Content(), "Sign In…"))
	f.mustHaveRun(t, "auth login backup --browser --kind program")
	if f.count("routines show backup --json") < 2 || f.count("routines trust backup --check --json") < 2 {
		t.Error("what's stored wasn't read again after signing in")
	}
	var asked string
	r.confirm = func(_, message, _ string, _ func()) { asked = message }
	test.Tap(button(t, r.Content(), "Delete…"))
	if asked != "Its copy, settings, trust and secrets are deleted. Its run history and data folder are kept." {
		t.Errorf("asked %q", asked)
	}
	if f.count("memory list --routine backup --json") != 0 {
		t.Error("asked for a program's memories")
	}
}

// A program that doesn't write: Dry Run runs it as it is; its secrets are
// stored, so there's nothing to sign in to.
func TestAProgramThatDoesntWrite(t *testing.T) {
	reads := strings.NewReplacer(`"writes": true`, `"writes": false`, `"stored": false`, `"stored": true`)
	replies := map[string]string{}
	for k, v := range backupReplies {
		replies[k] = v
	}
	for _, k := range []string{"routines show backup --json", "routines trust backup --check --json"} {
		b, err := os.ReadFile(filepath.Join("testdata", strings.TrimPrefix(replies[k], "@")))
		if err != nil {
			t.Fatal(err)
		}
		replies[k] = reads.Replace(string(b))
	}
	r, _, _ := newRoutineFor(t, "backup", replies)
	test.Tap(rowOf(t, r.Content(), "What it runs"))
	c := r.Content()
	mustShow(t, c, "It doesn't write: Dry Run runs it as it is.", "No: a dry run runs it as it is", "Stored")
	if len(buttons(c, "Sign In…")) != 0 {
		t.Error("Sign In… with every secret stored")
	}
}

// A program's runs: its summary, exit code, whether it was a dry run, when
// it finished, and its output, saying when it was cut down.
func TestAProgramsRuns(t *testing.T) {
	r, _, _ := newRoutineFor(t, "backup", backupReplies)
	r.ShowTab(RunsTab)
	c := r.Content()
	mustShow(t, c, "1 run", "Copied 3 files", "exit 0", "dry run", "Finished Today at", "copying notes.md",
		"[… 40 KiB of output left out …]", "It printed more than is kept")
	mustNotShow(t, c, "tool call")
}

// A program's settings: its description file, read-only, with what it
// says it does and its data folder; no model.
func TestAProgramsFile(t *testing.T) {
	r, _, _ := newRoutineFor(t, "backup", backupReplies)
	r.ShowTab(SettingsTab)
	c := r.Content()
	mustShow(t, c, "Program file", "Backs up my notes", "/home/me/.config/acme/programs/backup/program.yaml",
		"Data folder", "/home/me/.config/acme/program-data/backup", "executable: ./backup", "Read-only",
		"acme-auto routines update")
	mustNotShow(t, c, "Model")
	if len(all[*widget.Entry](c)) != 0 {
		t.Error("its file can be edited")
	}
}

// Long output scrolls in a box of its own; short output doesn't.
func TestAProgramsLongOutputScrolls(t *testing.T) {
	window(t) // a test app, for the theme
	scrolls := func(output string) bool {
		return len(all[*container.Scroll](programRun(cli.ProgramRun{Output: output}, nil, noon()))) > 0
	}
	if scrolls("one line") {
		t.Error("a line scrolls")
	}
	if !scrolls(strings.Repeat("line\n", outputLines+1)) {
		t.Error("long output doesn't scroll")
	}
}

// Run Now says "Starting…", disabled with every other control, from the tap
// until run status says it runs; then it's Stop, which says "Stopping…"
// until it no longer runs. A command that fails lets go at once.
func TestRunNowWaitsForTheRunToShow(t *testing.T) {
	r, f, _ := newRoutineFor(t, "standup", standupReplies)
	test.Tap(button(t, r.Content(), "Run Now"))
	f.mustHaveRun(t, "start standup --json")
	c := r.Content()
	if b := button(t, c, "Starting…"); !b.Disabled() || !button(t, c, "Dry Run").Disabled() || !button(t, c, "Pause").Disabled() {
		t.Fatal("Run Now isn't Starting…, or a control can be tapped meanwhile")
	}
	// A status that doesn't show it yet (a heartbeat) changes nothing.
	r.Update(statusFrom(t, "status-routines.json"))
	if len(buttons(r.Content(), "Starting…")) != 1 {
		t.Fatal("it let go before the run showed")
	}
	running := statusFrom(t, "status-routines.json")
	running.Routines[0].LastRun.Outcome = "running"
	r.Update(running)
	c = r.Content()
	if b := button(t, c, "Stop"); b.Disabled() || len(buttons(c, "Starting…")) != 0 {
		t.Fatal("the run shows, but Stop isn't there to tap")
	}
	test.Tap(button(t, c, "Stop"))
	if !button(t, r.Content(), "Stopping…").Disabled() {
		t.Fatal("Stop isn't Stopping…")
	}
	r.Update(statusFrom(t, "status-routines.json"))
	if b := button(t, r.Content(), "Run Now"); b.Disabled() {
		t.Fatal("stopped, but Run Now can't be tapped")
	}

	// The command fails: its error shows, and the controls are back at once.
	replies := map[string]string{"start standup --json": "!standup isn't trusted to run for real"}
	for k, v := range standupReplies {
		replies[k] = v
	}
	r2, _, _ := newRoutineFor(t, "standup", replies)
	test.Tap(button(t, r2.Content(), "Run Now"))
	mustShow(t, r2.Content(), "standup isn't trusted to run for real")
	if button(t, r2.Content(), "Run Now").Disabled() {
		t.Fatal("a failed Run Now left the controls disabled")
	}
}

package ui

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

var openMeetReplies = map[string]string{
	"automations show --json -- open-meet":            "@routine-open-meet.json",
	"settings list --routine open-meet --json":        "@routine-settings-open-meet.json",
	"runs --limit 50 --json -- open-meet":             "@runs-open-meet.json",
	"runs show --json -- open-meet/2026-11-21T093000": "@run-open-meet.json",
	"hooks trust open-meet --check --json":            "@trust-open-meet.json",
}

func newRoutineOnEvents(t *testing.T, name string, replies map[string]string) (*Hook, *fakeCLI, *[]string) {
	t.Helper()
	f := newFakeCLI(t, replies)
	var events []string
	h := NewHook(f.CLI, window(t), now, name, func() { events = append(events, "deleted") },
		func(w string) { events = append(events, "stream "+w) }, func() {})
	h.now = noon
	h.confirm = func(_, message, _ string, yes func()) {
		events = append(events, "asked: "+message)
		yes()
	}
	h.Update(statusFrom(t, "status-routines.json"))
	h.UpdateRows(rowsFrom(t, "automations.json"))
	h.Load()
	return h, f, &events
}

func TestARoutineOnEvents(t *testing.T) {
	h, f, events := newRoutineOnEvents(t, "open-meet", openMeetReplies)
	c := h.Content()
	mustShow(t, c, "open-meet", "Waiting for events", "Status", "Last run", "success", "event", "When it runs",
		"When a meeting.started event (from cal)", "cal: Paused", "What it runs", "Trusted")
	for _, gone := range []string{"Run Now", "Next run", "Memories", "Batches", "Not trusted", "Turn On…", "Staleness"} {
		mustNotShow(t, c, gone)
	}
	test.Tap(rowOf(t, c, "When it runs"))
	mustShow(t, h.Content(), "Polls every 30s", "meeting.started", "Runs up to 2m late", "At most 20 runs an hour")
	test.Tap(button(t, h.Content(), "cal"))
	test.Tap(rowOf(t, h.Content(), "What it runs"))
	mustShow(t, h.Content(), "/home/me/.config/acme/routines/open-meet/act", "meet-token", "Not stored")
	test.Tap(button(t, h.Content(), "Sign In…"))
	test.Tap(button(t, h.Content(), "Pause"))
	test.Tap(button(t, h.Content(), "Delete…"))
	f.mustHaveRun(t, "auth login open-meet --browser", "hooks pause open-meet --json", "hooks delete open-meet --json")
	if f.count("hooks trust open-meet --check --json") != 0 {
		t.Error("checked trust where Turn On isn't offered")
	}
	want := "stream cal,asked: Its folder, settings, trust, secrets and memories are deleted; its run history and data folder are kept.,deleted"
	if got := strings.Join(*events, ","); got != want {
		t.Fatalf("got %q", got)
	}
}

func TestRunningARoutineWithAnEvent(t *testing.T) {
	event := `{"id":"1","type":"meeting.started"}`
	replies := map[string]string{
		"hooks fire open-meet --dry-run --event-json " + event + " --json": `{"program":{"exitCode":0,"output":"would open it","dryRun":true}}`,
		"hooks fire open-meet --event-json " + event + " --json":           "!open-meet isn't trusted to run for real",
	}
	for k, v := range openMeetReplies {
		replies[k] = v
	}
	h, f, _ := newRoutineOnEvents(t, "open-meet", replies)
	test.Tap(button(t, h.Content(), "Fire…"))
	mustNotShow(t, h.Content(), "Fire open-meet with a sample event")
	fire := func() fyne.CanvasObject { return shownDialog(h.win) }
	c := fire()
	mustShow(t, c, "Fire open-meet with a sample event", "A program hook needs trusting even for a dry run.")
	editors := all[*widget.Entry](c)
	if len(editors) != 1 || !strings.Contains(editors[0].Text, `"type": "meeting.started"`) {
		t.Fatalf("the sample: %v", editors)
	}
	editors[0].SetText(event)
	test.Tap(button(t, fire(), "Dry Run"))
	mustShow(t, fire(), "How it went", "exit 0", "dry run", "would open it")
	runs := f.count("runs --limit 50 --json -- open-meet")
	test.Tap(button(t, fire(), "Fire"))
	mustShow(t, fire(), "open-meet isn't trusted to run for real")
	if f.count("runs --limit 50 --json -- open-meet") != runs+1 {
		t.Error("its runs weren't read after a real run")
	}
	test.Tap(button(t, fire(), "Close"))
	if h.fire.dialog != nil {
		t.Fatal("the dialog stayed open")
	}
}

var briefReplies = map[string]string{
	"automations show --json -- brief":     "@routine-brief.json",
	"settings list --routine brief --json": "[]",
	"runs --limit 50 --json -- brief":      `{"runs":[]}`,
	"memory list --routine brief --json":   "@memories-standup.json",
	"hooks trust brief --check --json":     "@trust-brief.json",
}

func TestTurningOnARoutineWithAllItReliesOn(t *testing.T) {
	replies := map[string]string{"hooks trust brief --yes --resume-all --json": "{}"}
	for k, v := range briefReplies {
		replies[k] = v
	}
	h, f, _ := newRoutineOnEvents(t, "brief", replies)
	h.turnOn.actions = func() []contract.Action {
		return append(h.actions(), contract.Action{Name: "turn-on-all", Label: "Turn On All", Review: true,
			Command: []string{"hooks", "trust", "brief", "--yes", "--resume-all"},
			Confirm: &contract.Confirm{Title: "Trust and Turn On All", Text: "It also turns on collector."}})
	}
	test.Tap(button(t, h.Content(), "Turn On…"))
	mustShow(t, review(t, h.turnOn), "It also turns on collector.", "Trust and Turn On")
	test.Tap(button(t, review(t, h.turnOn), "Trust and Turn On All"))
	f.mustHaveRun(t, "hooks trust brief --yes --resume-all --json")
	if h.turnOn.dialog != nil {
		t.Fatal("the review stayed open once it was all on")
	}
}

func TestTurningOnARoutineAndItsStream(t *testing.T) {
	replies := map[string]string{"hooks trust brief --yes --resume --json": "{}"}
	for k, v := range briefReplies {
		replies[k] = v
	}
	h, f, events := newRoutineOnEvents(t, "brief", replies)
	c := h.Content()
	mustShow(t, c, "Paused")
	if len(buttons(c, "Turn On…")) != 1 || len(buttons(c, "Resume")) != 0 || len(buttons(c, "Pause")) != 0 {
		t.Fatal("not one action, Trust and Turn On…, for a routine that's off")
	}
	test.Tap(button(t, c, "Turn On…"))
	c = review(t, h.turnOn)
	mustShow(t, c, "Turn on brief", "When a meeting.started event (from cal)", "Before you turn it on",
		"it can write (Bash) and acts on outside event data", "cal needs signing in",
		"It can be turned on now; it works once signed in", "Trusted with it", "The stream cal", "It tells brief something happened.",
		"The app zoom")
	mustNotShow(t, c, "Trusting it lets it run for real")
	test.Tap(rowOf(t, review(t, h.turnOn), "Details"))
	mustShow(t, review(t, h.turnOn), "Built-in tools", "Bash", "The stream cal", "Watches", "My calendar",
		"/home/me/.config/acme/streams/cal/watch", "cal-token", "The app zoom", "/home/me/.config/acme/apps/zoom/start",
		"SHA-256 5d41402abc4b…", "/home/me/.config/acme/apps/zoom/stop", "SHA-256 7d793037a076…")
	test.Tap(button(t, review(t, h.turnOn), "Sign In"))
	f.mustHaveRun(t, "auth login cal --browser")
	f.answer(t, "automations show --json -- brief", turnedOn(t, "routine-brief.json"))
	test.Tap(button(t, review(t, h.turnOn), "Trust and Turn On"))
	f.mustHaveRun(t, "hooks trust brief --yes --resume --json")
	if h.turnOn.dialog != nil {
		t.Fatal("the review stayed open once it was on")
	}
	if len(buttons(h.Content(), "Pause")) != 1 || len(buttons(h.Content(), "Turn On…")) != 0 {
		t.Fatal("it doesn't show as on")
	}
	if len(*events) != 0 {
		t.Fatalf("it sent me elsewhere: %q", *events)
	}
	h.ShowTab(MemoriesTab)
	mustShow(t, h.Content(), "The team channel is #team.")
	h.ShowTab(OverviewTab)
	test.Tap(rowOf(t, h.Content(), "When it runs"))
	mustShow(t, h.Content(), "One run gets every event that waited for it.")
}

func TestARoutinesRunsShowTheirEvents(t *testing.T) {
	h, _, _ := newRoutineOnEvents(t, "open-meet", openMeetReplies)
	h.ShowTab(RunsTab)
	c := h.Content()
	mustShow(t, c, "1 run", "Opened Meet", "event", "For this event", "meeting.started", "from cal", "m1", "exit 0",
		"opening https://meet.google.com/abc")
	found := false
	for _, l := range all[*widget.Label](c) {
		if strings.Contains(l.Text, `"title": "**Standup** <b>now</b>"`) {
			found = l.TextStyle.Monospace
		}
	}
	if !found {
		t.Error("its event's data isn't shown as plain monospace text")
	}
	for _, r := range all[*widget.RichText](c) {
		if strings.Contains(r.String(), "Standup") && !strings.Contains(r.String(), "**Standup** <b>now</b>") {
			t.Errorf("its event's data is read as markup: %q", r.String())
		}
	}
}

var inboxReplies = map[string]string{
	"streams show --json -- inbox":       "@stream-inbox.json",
	"streams trust inbox --check --json": "@trust-stream-inbox.json",
}

func TestAStreamsWindow(t *testing.T) {
	f := newFakeCLI(t, with(inboxReplies, map[string]string{"streams trust inbox --yes --json": "{}"}))
	var events []string
	w := NewStream(f.CLI, window(t), now, "inbox", func() { events = append(events, "deleted") },
		func(h string) { events = append(events, "routine "+h) })
	w.now = noon
	w.confirm = func(_, message, _ string, yes func()) {
		events = append(events, "asked: "+message)
		yes()
	}
	w.Update(statusFrom(t, "status-routines.json"))
	w.UpdateRows(rowsFrom(t, "automations.json"))
	w.Load()
	c := w.Content()
	mustShow(t, c, "inbox", "Runs live", "Paused", "the stream inbox isn't trusted (not trusted yet)", "Started", "Today at", "the stream inbox is failing: exit 1: no token", "Failing since",
		"Hooks listening", "1 hook", "triage", "What it runs", "/home/me/.config/acme/streams/inbox/watch", "SHA-256 1234567890ab…",
		"--all", "mail-token", "as $MAIL_TOKEN", "Not stored", "Stream file", "mode: live",
		"Events it prints", "An email arrives", "email.received", "Heard by triage", "An email is read", "No hook acts on it",
		"acme-auto streams update inbox --from <folder>/stream.yaml")
	mustNotShow(t, c, "Writes")
	test.Tap(all[*linkRow](c)[0])
	test.Tap(button(t, w.Content(), "Sign In…"))
	test.Tap(button(t, w.Content(), "Turn On…"))
	mustShow(t, w.Content(), "Turning on a hook that listens to it trusts it too; Turn On trusts it alone.")
	test.Tap(rowOf(t, review(t, w.turnOn), "Details"))
	mustShow(t, review(t, w.turnOn), "Turn on inbox", "its executable changed")
	test.Tap(button(t, review(t, w.turnOn), "Trust and Turn On"))
	test.Tap(button(t, w.Content(), "Delete…"))
	f.mustHaveRun(t, "auth login inbox --browser", "streams trust inbox --check --json", "streams trust inbox --yes --json",
		"streams delete inbox --json")
	want := "routine triage,asked: Its copy, settings, trust, secrets and state are deleted; the hooks listening to it stay.,deleted"
	if got := strings.Join(events, ","); got != want {
		t.Fatalf("got %q", got)
	}
}

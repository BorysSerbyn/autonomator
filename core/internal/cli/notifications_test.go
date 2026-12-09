package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/browser"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

// Clicking one of the app's notifications opens the app: one about a run
// shows that run in its routine's window, one about an update the app's
// updates, one about setup the app's setup, any other about the app shows
// the app.
// The core opens nothing.
func TestNotificationClick(t *testing.T) {
	var opened []string
	orig := browser.Open
	browser.Open = func(target string) error { opened = append(opened, target); return nil }
	t.Cleanup(func() { browser.Open = orig })

	a, set := enginetest.Fixture(t, map[string]string{"r": "queue"}, nil)
	r, _ := set.Find("r")
	if _, err := a.Execute(context.Background(), set, r, engine.RunOptions{}); err != nil {
		t.Fatal(err)
	}
	runID := lastRunID(t, a, "r")
	add := func(n notifications.Notification) string {
		n, err := notifications.Add(a.Layout.Notifications(), n, time.Now(), notifications.DefaultKeep)
		if err != nil {
			t.Fatal(err)
		}
		return n.ID
	}
	cfg := a.Layout.Config()
	click := func(id string) ClickOutput {
		t.Helper()
		out, err := cli(t, cfg, "notifications", "open", id, "--json")
		var got ClickOutput
		if err != nil || json.Unmarshal([]byte(out), &got) != nil {
			t.Fatalf("open %s: %s %v", id, out, err)
		}
		return got
	}

	id := add(notifications.Notification{Kind: notifications.KindFailure, Title: "r failed", Routine: "r", Run: runID})
	if got := click(id); got != (ClickOutput{Notification: id, Action: "show-run", Routine: "r", Run: runID}) {
		t.Fatalf("run click: %+v", got)
	}
	broken := add(notifications.Notification{Kind: notifications.KindFailure, Title: "h can't run", Routine: "h", Hook: true})
	if got := click(broken); got != (ClickOutput{Notification: broken, Action: "show-run", Routine: "h", Hook: true}) {
		t.Fatalf("hook click: %+v", got)
	}
	watcher := add(notifications.Notification{Kind: notifications.KindFailure, Title: "keys is failing", Watcher: "keys"})
	if got := click(watcher); got != (ClickOutput{Notification: watcher, Action: "show-watcher", Watcher: "keys"}) {
		t.Fatalf("watcher click: %+v", got)
	}
	link := add(notifications.Notification{Kind: notifications.KindRun, Title: "PR reviewed", URL: "https://github.com/o/r/pull/1", Routine: "r", Run: runID})
	if got := click(link); got != (ClickOutput{Notification: link, Action: "open-url", URL: "https://github.com/o/r/pull/1"}) {
		t.Fatalf("link click: %+v", got)
	}
	upd := add(notifications.Notification{Kind: notifications.KindApp, Title: "Updated"})
	if got := click(upd); got != (ClickOutput{Notification: upd, Action: "show-app"}) {
		t.Fatalf("app click: %+v", got)
	}
	installed := add(notifications.Notification{Kind: notifications.KindApp, Update: true, Title: "Updated to 2.0.0"})
	if got := click(installed); got != (ClickOutput{Notification: installed, Action: "show-updates"}) {
		t.Fatalf("update click: %+v", got)
	}
	setup := add(notifications.Notification{Kind: notifications.KindApp, Setup: true, Title: "Finish setting up"})
	if got := click(setup); got != (ClickOutput{Notification: setup, Action: "show-setup"}) {
		t.Fatalf("setup click: %+v", got)
	}
	if len(opened) != 0 {
		t.Fatalf("a click opened %v", opened)
	}
	// Delivered marking.
	if _, err := cli(t, cfg, "notifications", "delivered", id); err != nil {
		t.Fatal(err)
	}
	if out, _ := cli(t, cfg, "notifications", "list", "--pending", "--json"); strings.Contains(out, id) || !strings.Contains(out, upd) {
		t.Fatalf("pending: %s", out)
	}
}

// Clicking one waiting to be acknowledged acknowledges it, as ack would, and
// it's out of run status; clicking one that doesn't wait changes
// nothing, and one acknowledged already keeps its time.
func TestNotificationClickAcknowledges(t *testing.T) {
	a, _ := enginetest.Fixture(t, map[string]string{"r": "queue"}, nil)
	cfg := a.Layout.Config()
	add := func(n notifications.Notification) string {
		t.Helper()
		n, err := notifications.Add(a.Layout.Notifications(), n, time.Now(), notifications.DefaultKeep)
		if err != nil {
			t.Fatal(err)
		}
		return n.ID
	}
	click := func(id string) ClickOutput {
		t.Helper()
		out, err := cli(t, cfg, "notifications", "open", id, "--json")
		var got ClickOutput
		if err != nil || json.Unmarshal([]byte(out), &got) != nil {
			t.Fatalf("open %s: %s %v", id, out, err)
		}
		return got
	}
	get := func(id string) notifications.Notification {
		t.Helper()
		n, err := notifications.Get(a.Layout.Notifications(), id)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	// waiting is run status's count (the CLI's setup check may add a
	// reason of its own here, so not its health; the engine's test has it).
	waiting := func() int {
		t.Helper()
		s, err := runstatus.Load(a.Layout.RunStatus())
		if err != nil {
			t.Fatal(err)
		}
		return s.PendingAcknowledgements
	}
	plain := add(notifications.Notification{Kind: notifications.KindRun, Title: "FYI", Routine: "r", URL: "https://example.com/fyi"})
	asked := add(notifications.Notification{Kind: notifications.KindRun, Title: "Ana asked for a review", Body: "b",
		Acknowledge: true, Routine: "r", URL: "https://github.com/o/r/pull/2"})
	if err := a.SyncStatus(time.Now()); err != nil {
		t.Fatal(err)
	}
	if s, _ := runstatus.Load(a.Layout.RunStatus()); s.Health != runstatus.HealthAttention || s.PendingAcknowledgements != 1 {
		t.Fatalf("before: %+v", s)
	}
	// One that doesn't wait: nothing changes.
	if got := click(plain); got.Acknowledged || got.Action != "open-url" {
		t.Fatalf("plain click: %+v", got)
	}
	if n := get(plain); n.AcknowledgedAt != nil {
		t.Fatalf("plain acknowledged: %+v", n)
	}
	if w := waiting(); w != 1 {
		t.Fatalf("after a plain click: %d waiting", w)
	}
	// One that waits: acknowledged, and opened as before.
	if got := click(asked); got != (ClickOutput{Notification: asked, Action: "open-url", URL: "https://github.com/o/r/pull/2", Acknowledged: true}) {
		t.Fatalf("waiting click: %+v", got)
	}
	n := get(asked)
	if n.AcknowledgedAt == nil || n.Waiting() {
		t.Fatalf("not acknowledged: %+v", n)
	}
	if w := waiting(); w != 0 {
		t.Fatalf("after the click: %d waiting", w)
	}
	// Clicked again: acknowledged already, its time left alone.
	if got := click(asked); got.Acknowledged {
		t.Fatalf("second click: %+v", got)
	}
	if again := get(asked); !again.AcknowledgedAt.Equal(*n.AcknowledgedAt) {
		t.Fatalf("time moved: %v, was %v", again.AcknowledgedAt, n.AcknowledgedAt)
	}
	if out, err := cli(t, cfg, "notifications", "open", asked); err != nil || strings.Contains(out, "acknowledged") {
		t.Fatalf("text, acknowledged already: %s %v", out, err)
	}
	if _, err := cli(t, cfg, "notifications", "open", "nope"); err == nil {
		t.Fatal("opened an unknown notification")
	}
}

func lastRunID(t *testing.T, a *engine.App, routine string) string {
	t.Helper()
	run := lastRun(a, routine)
	if run == nil {
		t.Fatal("no run")
	}
	return routine + "/" + run.StartedAt.Format("2006-01-02T150405")
}

// Notifications waiting to be acknowledged: listed as waiting, in run
// status (attention) until `notifications ack`, one by one or all; doctor
// lists them as warnings, so it passes.
func TestNotificationsAck(t *testing.T) {
	a, _ := enginetest.Fixture(t, map[string]string{"r": "queue"}, nil)
	cfg := a.Layout.Config()
	var ids []string
	for _, title := range []string{"Ana asked for the report", "Ben asked for a review"} {
		n, err := notifications.Add(a.Layout.Notifications(), notifications.Notification{Kind: notifications.KindRun, Title: title, Body: "b", Acknowledge: true, Routine: "r"}, time.Now(), notifications.DefaultKeep)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, n.ID)
	}
	if err := a.SyncStatus(time.Now()); err != nil {
		t.Fatal(err)
	}
	var waiting []notifications.Notification
	if out, err := cli(t, cfg, "notifications", "list", "--waiting", "--json"); err != nil || json.Unmarshal([]byte(out), &waiting) != nil ||
		len(waiting) != 2 || !waiting[0].Acknowledge || waiting[0].AcknowledgedAt != nil {
		t.Fatalf("waiting: %s %v", out, err)
	}
	if out, _ := cli(t, cfg, "status"); !strings.Contains(out, "Needs acknowledgement") {
		t.Fatalf("status: %s", out)
	}
	if out, _ := cli(t, cfg, "status", "--json"); !strings.Contains(out, `"health": "attention"`) || !strings.Contains(out, `"pendingAcknowledgements": 2`) {
		t.Fatalf("status --json: %s", out)
	}
	if err := runstatus.Heartbeat(a.Layout.RunStatus(), time.Now(), time.Minute); err != nil {
		t.Fatal(err)
	}
	var doc DoctorOutput
	out, err := cli(t, cfg, "doctor", "--json")
	if err != nil || json.Unmarshal([]byte(out), &doc) != nil || !doc.OK || !strings.Contains(out, "notifications ack "+ids[0]) {
		t.Fatalf("doctor: %s", out)
	}
	for _, f := range doc.Findings {
		if f.Area == "notifications" && !f.Warning {
			t.Fatalf("a notification waiting is a problem: %+v", f)
		}
	}
	if _, err := cli(t, cfg, "notifications", "ack"); err == nil {
		t.Fatal("ack with nothing named")
	}
	if _, err := cli(t, cfg, "notifications", "ack", "--all", ids[0]); err == nil {
		t.Fatal("ack with both")
	}
	if out, err := cli(t, cfg, "notifications", "ack", ids[0]); err != nil || !strings.Contains(out, "Acknowledged 1: Ana asked") {
		t.Fatalf("ack: %s %v", out, err)
	}
	if out, _ := cli(t, cfg, "status"); !strings.Contains(out, "Needs acknowledgement") {
		t.Fatalf("status: %s", out)
	}
	var past []notifications.Notification
	if out, err := cli(t, cfg, "notifications", "list", "--acknowledged", "--json"); err != nil || json.Unmarshal([]byte(out), &past) != nil ||
		len(past) != 1 || past[0].ID != ids[0] || past[0].AcknowledgedAt == nil {
		t.Fatalf("acknowledged: %s %v", out, err)
	}
	if _, err := cli(t, cfg, "notifications", "list", "--acknowledged", "--waiting"); err == nil {
		t.Fatal("--acknowledged with --waiting")
	}
	var acked AckOutput
	if out, err := cli(t, cfg, "notifications", "ack", "--all", "--json"); err != nil || json.Unmarshal([]byte(out), &acked) != nil ||
		len(acked.Acknowledged) != 1 || acked.Acknowledged[0].ID != ids[1] {
		t.Fatalf("ack --all: %s %v", out, err)
	}
	if out, _ := cli(t, cfg, "status"); strings.Contains(out, "Acknowledgement") {
		t.Fatalf("still waiting: %s", out)
	}
	if out, _ := cli(t, cfg, "notifications", "list", "--waiting", "--json"); strings.TrimSpace(out) != "[]" {
		t.Fatalf("waiting after: %s", out)
	}
}

// `notifications list --json` gives each one's source and whether it
// waits, those waiting first, then the rest newest first; --source filters
// by source and --limit cuts it.
func TestNotificationsListSources(t *testing.T) {
	a, _ := enginetest.Fixture(t, map[string]string{"r": "queue"}, nil)
	cfg := a.Layout.Config()
	now := time.Now()
	add := func(n notifications.Notification, ago time.Duration) string {
		n, err := notifications.Add(a.Layout.Notifications(), n, now.Add(-ago), notifications.DefaultKeep)
		if err != nil {
			t.Fatal(err)
		}
		return n.ID
	}
	wait := add(notifications.Notification{Kind: notifications.KindRun, Title: "ask", Body: "b", Acknowledge: true, Routine: "r"}, 3*time.Hour)
	failed := add(notifications.Notification{Kind: notifications.KindFailure, Title: "r failed", Routine: "r"}, 2*time.Hour)
	note := add(notifications.Notification{Kind: notifications.KindRun, Title: "done", Routine: "r"}, time.Hour)
	list := func(args ...string) []notifications.ListedNotification {
		t.Helper()
		out, err := cli(t, cfg, append([]string{"notifications", "list", "--json"}, args...)...)
		var got []notifications.ListedNotification
		if err != nil || json.Unmarshal([]byte(out), &got) != nil {
			t.Fatalf("list %v: %s %v", args, out, err)
		}
		return got
	}
	got := list()
	if len(got) != 3 || got[0].ID != wait || !got[0].Waiting || got[0].Source != "run" ||
		got[1].ID != note || got[1].Waiting || got[2].ID != failed || got[2].Source != "system" {
		t.Fatalf("list: %+v", got)
	}
	if got := list("--source", "system"); len(got) != 1 || got[0].ID != failed {
		t.Fatalf("system: %+v", got)
	}
	if got := list("--source", "run", "--limit", "1"); len(got) != 1 || got[0].ID != wait {
		t.Fatalf("run, limit 1: %+v", got)
	}
	if _, err := cli(t, cfg, "notifications", "list", "--source", "routine"); err == nil {
		t.Fatal("an unknown source")
	}
	if _, err := cli(t, cfg, "notifications", "list", "--limit", "-1"); err == nil {
		t.Fatal("a negative limit")
	}
}

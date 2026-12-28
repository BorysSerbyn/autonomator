package tray

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

const two = `[
 {"id":"n1","at":"2026-11-17T08:00:00Z","kind":"failure","title":"standup failed","body":"tracker: token expired","routine":"standup","run":"r-42"},
 {"id":"n2","at":"2026-11-17T08:01:00Z","kind":"app","title":"Updated to v2.2.0"}
]`

func notesIn(t *testing.T, list string) (pending []contract.ListedNotification) {
	t.Helper()
	if err := json.Unmarshal([]byte(list), &pending); err != nil {
		t.Fatal(err)
	}
	return pending
}

func (f *fakeCLI) marks(ids ...string) {
	f.t.Helper()
	f.answer("notifications delivered --json -- "+strings.Join(ids, " "), `{"delivered":["`+strings.Join(ids, `","`)+`"]}`)
}

func TestAPendingNotificationIsShownByTheFrontendThatMarksItDelivered(t *testing.T) {
	f := newFakeCLI(t)
	f.answer("notifications delivered --json -- n1 n2", `{"delivered":["n1"]}`)
	tr, _, n, _ := newTray(t, f)
	tr.notifier.Deliver(notesIn(t, two))
	tr.notifier.TryAgain()
	want := map[uint32]Note{1: {Summary: "standup failed", Body: "tracker: token expired", Actions: []string{"default", "Open"}}}
	if !reflect.DeepEqual(n.notes, want) {
		t.Fatalf("n2 was marked by another, and this posted %+v", n.notes)
	}
}

func TestUnshownNotificationsStayPendingAndAreTriedAgain(t *testing.T) {
	f := newFakeCLI(t)
	f.marks("n1", "n2")
	f.marks("n1")
	pending := notesIn(t, two)
	tr, _, n, _ := newTray(t, f)
	n.refuse["standup failed"] = true
	tr.notifier.Deliver(pending)
	if !f.hasRun("notifications delivered --undo --json -- n1") {
		t.Fatalf("still marked delivered: %q", f.ran())
	}
	delete(n.refuse, "standup failed")
	tr.notifier.Deliver(pending[:1])
	if n.count() != 1 {
		t.Fatalf("tried again as soon as it's pending again, so one that can't be shown is tried without end: %+v", n.notes)
	}
	tr.notifier.TryAgain()
	if n.find("standup failed") == 0 {
		t.Fatalf("not tried again: %+v %q", n.notes, f.ran())
	}
}

func TestNotificationsHeardWhileTheCoreDoesntAnswerAreTriedAgain(t *testing.T) {
	f := newFakeCLI(t)
	f.fail("notifications delivered --json -- n1 n2", "the daemon isn't running")
	tr, _, n, _ := newTray(t, f)
	tr.notifier.Deliver(notesIn(t, two))
	if n.count() != 0 {
		t.Fatalf("shown though it may be another's: %+v", n.notes)
	}
	if err := os.Remove(filepath.Join(f.dir, "answers", "notifications_delivered_--json_--_n1_n2.fail")); err != nil {
		t.Fatal(err)
	}
	f.marks("n1", "n2")
	tr.notifier.TryAgain()
	if n.count() != 2 {
		t.Fatalf("not tried again: %+v %q", n.notes, f.ran())
	}
}

func TestAClickShowsWhatTheCoreSays(t *testing.T) {
	f := newFakeCLI(t)
	pending := notesIn(t, strings.TrimSuffix(two, "\n]")+`,
 {"id":"n3","at":"2026-11-17T08:02:00Z","kind":"app","setup":true,"title":"Finish setting up","body":"Still to do: Model backend"}
]`)
	f.marks("n1", "n2", "n3")
	f.answer("notifications open --json -- n1", `{"notification":"n1","action":"show-run","routine":"standup","run":"r-42"}`)
	f.answer("notifications open --json -- n2", `{"notification":"n2","action":"show-updates"}`)
	f.answer("notifications open --json -- n3", `{"notification":"n3","action":"show-setup"}`)
	tr, _, n, w := newTray(t, f)
	tr.notifier.Deliver(pending)

	tr.Desk().Invoked(n.find("standup failed"), "default")
	eventually(t, "the routine on its run", func() bool {
		return w.has(Window{Kind: AutomationWindow, Name: "standup", Run: "r-42"})
	})
	if !f.hasRun("notifications open --json -- n1") {
		t.Fatalf("%q", f.ran())
	}
	tr.Desk().Invoked(n.find("Updated to v2.2.0"), "default")
	eventually(t, "the Manage Updates window", func() bool { return w.has(Window{Kind: UpdatesWindow}) })
	tr.Desk().Invoked(n.find("Finish setting up"), "default")
	eventually(t, "the Setup window", func() bool { return w.has(Window{Kind: SetupWindow}) })

	before := len(f.ran())
	tr.Desk().Invoked(n.find("standup failed"), "dismissed")
	tr.Desk().Invoked(999, "default")
	tr.Desk().Closed(n.find("standup failed"))
	tr.Desk().Invoked(n.find("standup failed"), "default")
	if len(f.ran()) != before {
		t.Fatalf("ran %q", f.ran()[before:])
	}
}

func TestAClickThatFailsSaysWhy(t *testing.T) {
	f := newFakeCLI(t)
	pending := notesIn(t, two)
	f.marks("n1", "n2")
	f.fail("notifications open --json -- n1", "no notification n1")
	tr, _, n, _ := newTray(t, f)
	tr.notifier.Deliver(pending)
	tr.Desk().Invoked(n.find("standup failed"), "default")
	eventually(t, "the alert", func() bool { return n.find("Couldn't open the notification") != 0 })
	if got := n.note(n.find("Couldn't open the notification")); got.Body != "no notification n1" || got.Actions != nil {
		t.Fatalf("%+v", got)
	}
}

func TestAcknowledgeOnANotification(t *testing.T) {
	f := newFakeCLI(t)
	pending := notesIn(t, `[{"id":"n7","at":"2026-11-23T09:00:00Z","kind":"run",`+
		`"title":"Door open","routine":"front-door","run":"r-7","urgent":true,"acknowledge":true,"source":"run","waiting":true}]`)
	f.marks("n7")
	f.answer("notifications open --json -- n7", `{"notification":"n7","action":"show-run","routine":"front-door","run":"r-7"}`)
	tr, _, n, w := newTray(t, f)
	tr.notifier.Deliver(pending)
	want := Note{Summary: "Door open", Actions: []string{"default", "Open", "acknowledge", "Acknowledge"}, Persistent: true, Urgent: true}
	if got := n.notes[n.find("Door open")]; !reflect.DeepEqual(got, want) {
		t.Fatalf("posted %+v", got)
	}
	tr.Desk().Invoked(n.find("Door open"), "default")
	eventually(t, "the routine on its run", func() bool {
		return w.has(Window{Kind: AutomationWindow, Name: "front-door", Run: "r-7"})
	})
	if f.hasRun("notifications ack --json -- n7") {
		t.Fatal("a click acknowledged it")
	}
	tr.Desk().Invoked(n.find("Door open"), "acknowledge")
	eventually(t, "it to be acknowledged", func() bool { return f.hasRun("notifications ack --json -- n7") })
}

func TestAClickOpensItsLink(t *testing.T) {
	f := newFakeCLI(t)
	pending := notesIn(t, `[{"id":"n9","at":"2026-11-23T09:00:00Z","kind":"run",`+
		`"title":"Review requested","url":"https://github.com/acme/app/pull/7"}]`)
	f.marks("n9")
	f.answer("notifications open --json -- n9", `{"notification":"n9","action":"open-url","url":"https://github.com/acme/app/pull/7"}`)
	tr, _, n, w := newTray(t, f)
	opened := make(chan string, 1)
	tr.openURL = func(u string) error { opened <- u; return nil }
	tr.notifier.Deliver(pending)
	tr.Desk().Invoked(n.find("Review requested"), "default")
	select {
	case u := <-opened:
		if u != "https://github.com/acme/app/pull/7" {
			t.Fatalf("opened %q", u)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the link didn't open")
	}
	if f.hasRun("notifications ack --json -- n9") || w.has(Window{Kind: AutomationsWindow}) {
		t.Fatal("a click acknowledged it, or opened a window")
	}
}

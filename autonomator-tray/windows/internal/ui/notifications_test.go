package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

const list = "notifications list --limit 51 --json"

func notificationRows(n *Notifications) []*linkRow { return all[*linkRow](n.Content()) }

func pillNamed(t *testing.T, n *Notifications, name string) *pill {
	t.Helper()
	for _, p := range all[*pill](n.Content()) {
		if p.label == name {
			return p
		}
	}
	t.Fatalf("no %q pill", name)
	return nil
}

func waitingNotes(n int) string {
	var notes []string
	for i := range n {
		notes = append(notes, fmt.Sprintf(`{"id":"w%d","at":"2026-11-21T09:00:00Z","source":"system","title":"t","waiting":true}`, i))
	}
	return "[" + strings.Join(notes, ",") + "]"
}

func unchanged(context.Context, func()) {}

const waiting = "notifications list --waiting --json"

func TestTheNotificationsScreen(t *testing.T) {
	f := newFakeCLI(t, map[string]string{list: "@notifications.json", waiting: waitingNotes(73),
		"notifications ack --all --json": "!the notifications file is locked"})
	var changed func()
	n := NewNotifications(f.CLI, func(_ context.Context, tell func()) { changed = tell }, now, nil)
	n.now = noon
	n.UpdateWords(appWords(t))
	n.Load()
	c := n.Content()
	mustShow(t, c, "Notifications", "73 need acknowledgement. The dot stays yellow until you acknowledge them.",
		"Needs acknowledgement", "System", "Automations",
		"Door open", "Scout found a match", "**3** new listings <b>now</b>", "standup failed", "tracker: token expired",
		"PR reviewed", "Updated to 5.1.0", "Today at", "Yesterday at")
	rows := notificationRows(n)
	if len(rows) != 5 {
		t.Fatalf("%d rows", len(rows))
	}
	order := strings.Join(texts(c), "\n")
	if strings.Index(order, "Door open") > strings.Index(order, "Scout found") || strings.Index(order, "Scout found") > strings.Index(order, "standup failed") {
		t.Fatalf("not in the core's order:\n%s", order)
	}
	if len(buttons(c, "Acknowledge")) != 2 || len(buttons(c, "Acknowledge All")) != 1 {
		t.Fatal("not Acknowledge on each waiting, and Acknowledge All")
	}
	test.Tap(buttons(c, "Acknowledge")[0])
	test.Tap(button(t, n.Content(), "Acknowledge All"))
	f.mustHaveRun(t, "notifications ack --json -- n8", "notifications ack --all --json")
	mustShow(t, n.Content(), "Couldn't acknowledge", "the notifications file is locked")

	f.answer(t, waiting, waitingNotes(1))
	changed()
	mustShow(t, n.Content(), "1 needs acknowledgement. The dot stays yellow until you acknowledge it.")
	if len(buttons(n.Content(), "Acknowledge All")) != 0 {
		t.Error("Acknowledge All for one")
	}
}

func TestTheNotificationsFilters(t *testing.T) {
	f := newFakeCLI(t, map[string]string{
		list: "@notifications.json",
		"notifications list --limit 51 --waiting --json":       "[]",
		"notifications list --limit 51 --source system --json": `[{"id":"n4","at":"2026-11-20T08:00:00Z","source":"system","title":"Updated to 5.1.0"}]`,
		"notifications list --limit 51 --source run --json":    "[]",
	})
	n := NewNotifications(f.CLI, unchanged, now, nil)
	n.now = noon
	n.UpdateWords(appWords(t))
	n.Load()
	test.Tap(pillNamed(t, n, "System"))
	f.mustHaveRun(t, "notifications list --limit 51 --source system --json")
	if !pillNamed(t, n, "System").chosen || pillNamed(t, n, "Automations").chosen {
		t.Fatal("System not the one chosen")
	}
	mustShow(t, n.Content(), "Updated to 5.1.0")
	mustNotShow(t, n.Content(), "Door open")
	test.Tap(pillNamed(t, n, "System"))
	if f.count(list) != 2 || pillNamed(t, n, "System").chosen {
		t.Fatalf("tapped again, not all of them: %v", f.ran())
	}
	mustShow(t, n.Content(), "Door open", "Updated to 5.1.0")
	for name, empty := range map[string]string{
		"Needs acknowledgement": "All caught up", "Automations": "No notifications from automations",
	} {
		test.Tap(pillNamed(t, n, name))
		mustShow(t, n.Content(), empty)
		test.Tap(pillNamed(t, n, name))
	}
	f.mustHaveRun(t, "notifications list --limit 51 --waiting --json", "notifications list --limit 51 --source run --json")

	none := NewNotifications(newFakeCLI(t, map[string]string{list: "[]"}).CLI, unchanged, now, nil)
	none.UpdateWords(appWords(t))
	none.Load()
	mustShow(t, none.Content(), "No notifications", "What the app and your automations tell you shows here.")
	failing := NewNotifications(newFakeCLI(t, map[string]string{list: "!the notifications file is locked"}).CLI, unchanged, now, nil)
	failing.UpdateWords(appWords(t))
	failing.Load()
	mustShow(t, failing.Content(), "Couldn't read notifications", "the notifications file is locked")
}

func TestAChosenFilterIsMarkedAtOnceAndItsListComesWhole(t *testing.T) {
	system := "notifications list --limit 51 --source system --json"
	f := newFakeCLI(t, map[string]string{list: "@notifications.json", system: `[{"id":"n4","at":"2026-11-20T08:00:00Z","source":"system","title":"Updated to 5.1.0"}]`})
	n := NewNotifications(f.CLI, unchanged, now, nil)
	n.UpdateWords(appWords(t))
	n.Load()
	reads, patience := &held{}, &clock{}
	n.async, n.after = reads.async, patience.after
	choose := func() {
		test.Tap(pillNamed(t, n, "System"))
		mustShow(t, n.Content(), "Door open")
	}
	choose()
	if !pillNamed(t, n, "System").chosen {
		t.Fatal("the click isn't marked")
	}
	reads.drain()
	mustNotShow(t, n.Content(), "Door open")
	mustShow(t, n.Content(), "Updated to 5.1.0")

	test.Tap(pillNamed(t, n, "System"))
	reads.drain()
	choose()
	patience.pass()
	mustNotShow(t, n.Content(), "Door open")
	reads.drain()
	if !spinning(n.Content()) {
		t.Fatal("it said that it's read for a moment only")
	}
	patience.pass()
	mustShow(t, n.Content(), "Updated to 5.1.0")
}

func TestClickingANotification(t *testing.T) {
	f := newFakeCLI(t, map[string]string{
		list:                              "@notifications.json",
		"notifications open --json -- n6": `{"notification":"n6","action":"show-run","routine":"standup","run":"standup/2026-11-21T110000"}`,
		"notifications open --json -- n5": `{"notification":"n5","action":"open-url","url":"https://github.com/o/r/pull/1"}`,
		"notifications open --json -- n4": "!no notification n4",
	})
	var shown []contract.ClickOutput
	var opened []string
	n := NewNotifications(f.CLI, unchanged, now, func(c contract.ClickOutput) { shown = append(shown, c) })
	n.openURL = func(u string) error { opened = append(opened, u); return nil }
	n.now = noon
	n.UpdateWords(appWords(t))
	n.Load()
	rows := notificationRows(n)
	test.Tap(rows[2])
	if len(shown) != 1 || shown[0].Action != "show-run" || shown[0].Hook != "standup" || shown[0].Run != "standup/2026-11-21T110000" {
		t.Fatalf("shown %+v", shown)
	}
	test.Tap(rows[3])
	if len(opened) != 1 || opened[0] != "https://github.com/o/r/pull/1" || len(shown) != 1 {
		t.Fatalf("opened %v, shown %+v", opened, shown)
	}
	n.openURL = func(string) error { return errors.New("no browser") }
	test.Tap(notificationRows(n)[3])
	mustShow(t, n.Content(), "Couldn't open it", "no browser")
	test.Tap(notificationRows(n)[4])
	mustShow(t, n.Content(), "no notification n4")

}

func TestEachNotificationHasTheIconTheCoreSays(t *testing.T) {
	for icon, want := range map[string]fyne.Resource{"bolt": BoltIcon, "clock": ClockIcon, "gear": theme.SettingsIcon()} {
		if got := notificationIcon(contract.ListedNotification{Icon: icon, Notification: contract.Notification{Source: "run"}}); got != want {
			t.Errorf("%s: %s", icon, got.Name())
		}
	}
}

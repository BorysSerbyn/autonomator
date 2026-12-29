package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

func fromTestdata(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile("testdata/notifications.json")
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func following(t *testing.T, f *fakeCLI, show func(contract.ClickOutput)) (n *Notifications, push func(line []byte)) {
	t.Helper()
	n = NewNotifications(f.CLI, func(_ context.Context, on func([]byte), _ ...string) func([]byte) {
		push = on
		return nil
	}, now, show)
	n.now = noon
	n.UpdateWords(appWords(t))
	n.Load()
	return n, push
}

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

func TestTheNotificationsScreen(t *testing.T) {
	f := newFakeCLI(t, map[string]string{"notifications ack --all --json": "!the notifications file is locked"})
	n, push := following(t, f, nil)
	if !spinning(n.Content()) {
		t.Fatal("nothing was heard yet, and it doesn't say that it's read")
	}
	push(fromTestdata(t))
	c := n.Content()
	mustShow(t, c, "Notifications", "2 need acknowledgement. The dot stays yellow until you acknowledge them.",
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

	push([]byte(waitingNotes(1)))
	mustShow(t, n.Content(), "1 needs acknowledgement. The dot stays yellow until you acknowledge it.")
	if len(buttons(n.Content(), "Acknowledge All")) != 0 {
		t.Error("Acknowledge All for one")
	}

	push([]byte(waitingNotes(notificationsPage + 3)))
	if got := len(notificationRows(n)); got != notificationsPage {
		t.Fatalf("%d rows at first", got)
	}
	test.Tap(button(t, n.Content(), "Show More"))
	if got := len(notificationRows(n)); got != notificationsPage+3 || len(buttons(n.Content(), "Show More")) != 0 {
		t.Fatalf("%d rows after Show More", got)
	}
}

func TestTheNotificationsFilters(t *testing.T) {
	n, push := following(t, newFakeCLI(t, nil), nil)
	push(fromTestdata(t))
	test.Tap(pillNamed(t, n, "System"))
	if !pillNamed(t, n, "System").chosen || pillNamed(t, n, "Automations").chosen {
		t.Fatal("System not the one chosen")
	}
	mustShow(t, n.Content(), "standup failed", "Updated to 5.1.0")
	mustNotShow(t, n.Content(), "Door open")
	test.Tap(pillNamed(t, n, "Needs acknowledgement"))
	mustShow(t, n.Content(), "Door open", "Scout found a match")
	mustNotShow(t, n.Content(), "PR reviewed")
	test.Tap(pillNamed(t, n, "Needs acknowledgement"))
	if pillNamed(t, n, "Needs acknowledgement").chosen {
		t.Fatal("still chosen when tapped again")
	}
	mustShow(t, n.Content(), "Door open", "Updated to 5.1.0")

	push([]byte(`{"error":"the daemon isn't running"}`))
	mustShow(t, n.Content(), "Couldn't read notifications", "the daemon isn't running")
	push([]byte("[]"))
	mustNotShow(t, n.Content(), "Couldn't read notifications")
	mustShow(t, n.Content(), "No notifications", "What the app and your automations tell you shows here.")
	for name, empty := range map[string]string{
		"Needs acknowledgement": "All caught up", "Automations": "No notifications from automations",
	} {
		test.Tap(pillNamed(t, n, name))
		mustShow(t, n.Content(), empty)
	}
}

func TestClickingANotification(t *testing.T) {
	f := newFakeCLI(t, map[string]string{
		"notifications open --json -- n6": `{"notification":"n6","action":"show-run","routine":"standup","run":"standup/2026-11-21T110000"}`,
		"notifications open --json -- n5": `{"notification":"n5","action":"open-url","url":"https://github.com/o/r/pull/1"}`,
		"notifications open --json -- n4": "!no notification n4",
	})
	var shown []contract.ClickOutput
	var opened []string
	n, push := following(t, f, func(c contract.ClickOutput) { shown = append(shown, c) })
	n.openURL = func(u string) error { opened = append(opened, u); return nil }
	push(fromTestdata(t))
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

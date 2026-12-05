package ui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/automator-tray/internal/cli"
)

// list is the command the screen reads a page with.
const list = "notifications list --local --limit 51 --json"

// notificationRows are the screen's rows, in order.
func notificationRows(n *Notifications) []*linkRow { return all[*linkRow](n.Content()) }

// pillNamed is the pill named name.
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

// Every notification, in the core's order, as a row: its source's icon,
// its title, when, its text cut to two lines; one waiting taller, its text
// cut to four lines and Acknowledge under it;
// what waits is counted from run status, with Acknowledge All for more
// than one.
func TestTheNotificationsScreen(t *testing.T) {
	f := newFakeCLI(t, map[string]string{list: "@notifications.json", "notifications ack --all --json": "!the notifications file is locked"})
	n := NewNotifications(f.CLI, now, nil)
	n.now = noon
	n.Update(&cli.RunStatus{Waiting: []cli.Waiting{{ID: "n8"}, {ID: "n7"}}})
	c := n.Content()
	mustShow(t, c, "Notifications", "2 need acknowledgement. The dot stays yellow until you acknowledge them.",
		"Needs acknowledgement", "System", "Routines & hooks",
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
	// The text is one line of words, cut to two lines with an ellipsis.
	var cut *widget.RichText
	for _, r := range all[*widget.RichText](rows[0]) {
		if strings.Contains(r.String(), "line 1 of the scout's report") {
			cut = r
		}
	}
	if cut == nil || strings.Contains(cut.String(), "\n") || cut.Truncation != fyne.TextTruncateEllipsis {
		t.Fatalf("text not cut: %+v", cut)
	}
	line := fyne.MeasureText("M", theme.TextSize(), fyne.TextStyle{}).Height
	if h := clipped("x", 2).MinSize().Height; h < 2*line || h > 3*line+2*theme.InnerPadding() {
		t.Fatalf("two lines are %v tall (a line: %v)", h, line)
	}
	// One waiting is taller: four lines of text, and Acknowledge on a line
	// of its own under it, not beside the text.
	if h := clipped("x", waitingLines).MinSize().Height; h < 4*line {
		t.Fatalf("four lines are %v tall (a line: %v)", h, line)
	}
	waitingRow, plainRow := rows[0], rows[2]
	if waitingRow.MinSize().Height <= plainRow.MinSize().Height+line {
		t.Errorf("a waiting row (%v) isn't taller than another (%v)", waitingRow.MinSize().Height, plainRow.MinSize().Height)
	}
	if len(buttons(waitingRow, "Acknowledge")) != 1 || len(waitingRow.trailing) != 0 {
		t.Error("Acknowledge isn't under the text, on a line of its own")
	}
	// The icon says where it came from: a hook's bolt, a routine's clock,
	// the app's gear.
	for i, want := range []fyne.Resource{BoltIcon, ClockIcon, theme.SettingsIcon(), ClockIcon, theme.SettingsIcon()} {
		if got := notificationIcon(n.list[i]); got != want {
			t.Errorf("row %d: icon %s, want %s", i, got.Name(), want.Name())
		}
	}

	test.Tap(buttons(c, "Acknowledge")[0])
	test.Tap(button(t, n.Content(), "Acknowledge All"))
	f.mustHaveRun(t, "notifications ack n8 --json", "notifications ack --all --json")
	mustShow(t, n.Content(), "Couldn't acknowledge", "the notifications file is locked")

	// Run status the same: read again, but drawn again only when it changed.
	before := n.scroll.Content
	n.Update(&cli.RunStatus{Waiting: []cli.Waiting{{ID: "n8"}, {ID: "n7"}}})
	if n.scroll.Content != before {
		t.Error("redrawn with nothing changed")
	}
	n.Update(&cli.RunStatus{Waiting: []cli.Waiting{{ID: "n8"}}})
	mustShow(t, n.Content(), "1 needs acknowledgement. The dot stays yellow until you acknowledge it.")
	if len(buttons(n.Content(), "Acknowledge All")) != 0 {
		t.Error("Acknowledge All for one")
	}
}

// A pill shows only those of its filter; tapping it again shows them all.
// Each filter says when there are none.
func TestTheNotificationsFilters(t *testing.T) {
	f := newFakeCLI(t, map[string]string{
		list: "@notifications.json",
		"notifications list --local --waiting --limit 51 --json":       "[]",
		"notifications list --local --source system --limit 51 --json": `[{"id":"n4","at":"2026-11-20T08:00:00Z","kind":"app","source":"system","title":"Updated to 5.1.0"}]`,
		"notifications list --local --source run --limit 51 --json":    "[]",
	})
	n := NewNotifications(f.CLI, now, nil)
	n.now = noon
	n.Load()
	test.Tap(pillNamed(t, n, "System"))
	f.mustHaveRun(t, "notifications list --local --source system --limit 51 --json")
	if !pillNamed(t, n, "System").chosen || pillNamed(t, n, "Routines & hooks").chosen {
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
		"Needs acknowledgement": "All caught up", "Routines & hooks": "No notifications from routines or hooks",
	} {
		test.Tap(pillNamed(t, n, name))
		mustShow(t, n.Content(), empty)
		test.Tap(pillNamed(t, n, name))
	}
	f.mustHaveRun(t, "notifications list --local --waiting --limit 51 --json", "notifications list --local --source run --limit 51 --json")

	none := NewNotifications(newFakeCLI(t, map[string]string{list: "[]"}).CLI, now, nil)
	none.Load()
	mustShow(t, none.Content(), "No notifications", "What the app, your routines and your hooks tell you shows here.")
	failing := NewNotifications(newFakeCLI(t, map[string]string{list: "!the notifications file is locked"}).CLI, now, nil)
	failing.Load()
	mustShow(t, failing.Content(), "Couldn't read notifications", "the notifications file is locked")
}

// A click on a row does what a click on the notification does: its link
// opens, anything else shows in the app's window. A right-click copies its
// title or text.
func TestClickingANotification(t *testing.T) {
	f := newFakeCLI(t, map[string]string{
		list:                           "@notifications.json",
		"notifications open n6 --json": `{"notification":"n6","action":"show-run","routine":"standup","run":"standup/2026-11-21T110000"}`,
		"notifications open n5 --json": `{"notification":"n5","action":"open-url","url":"https://github.com/o/r/pull/1"}`,
		"notifications open n4 --json": "!no notification n4",
	})
	var shown []cli.ClickOutput
	var opened []string
	n := NewNotifications(f.CLI, now, func(c cli.ClickOutput) { shown = append(shown, c) })
	n.openURL = func(u string) error { opened = append(opened, u); return nil }
	n.now = noon
	n.Load()
	rows := notificationRows(n)
	test.Tap(rows[2])
	if len(shown) != 1 || shown[0].Action != "show-run" || shown[0].Routine != "standup" || shown[0].Run != "standup/2026-11-21T110000" {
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

	got := clipboard(t)
	m := copyMenu(notificationRows(n)[2].copies)
	if m == nil || len(m.Items) != 2 || m.Items[0].Label != "Copy Title" || m.Items[1].Label != "Copy Text" {
		t.Fatalf("copy menu %+v", m)
	}
	m.Items[0].Action()
	m.Items[1].Action()
	if strings.Join(*got, "|") != "standup failed|tracker: token expired" {
		t.Fatalf("copied %q", *got)
	}
	if m := copyMenu(notificationRows(n)[4].copies); len(m.Items) != 1 {
		t.Fatal("Copy Text for one with no text")
	}
}

// A page at a time: Show More asks for the next; a filter starts again on
// the first.
func TestNotificationPages(t *testing.T) {
	page := func(from, count int) string {
		var items []string
		for i := from; i < from+count; i++ {
			items = append(items, fmt.Sprintf(`{"id":"n%d","at":"2026-11-21T09:00:00Z","kind":"app","source":"system","title":"Note %d"}`, i, i))
		}
		return "[" + strings.Join(items, ",") + "]"
	}
	f := newFakeCLI(t, map[string]string{
		list: page(1, 51),
		"notifications list --local --limit 101 --json":                page(1, 60),
		"notifications list --local --source system --limit 51 --json": page(1, 3),
	})
	n := NewNotifications(f.CLI, now, nil)
	n.now = noon
	n.Load()
	if rows := notificationRows(n); len(rows) != 50 {
		t.Fatalf("%d rows on the first page", len(rows))
	}
	mustNotShow(t, n.Content(), "Note 51")
	test.Tap(button(t, n.Content(), "Show More"))
	f.mustHaveRun(t, "notifications list --local --limit 101 --json")
	if rows := notificationRows(n); len(rows) != 60 {
		t.Fatalf("%d rows after Show More", len(rows))
	}
	if len(buttons(n.Content(), "Show More")) != 0 {
		t.Fatal("Show More with none left")
	}
	test.Tap(pillNamed(t, n, "System"))
	if rows := notificationRows(n); len(rows) != 3 || len(buttons(n.Content(), "Show More")) != 0 {
		t.Fatalf("%d rows for the filter", len(rows))
	}
}

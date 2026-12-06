//go:build unix

package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
)

func TestRemoteNotifications(t *testing.T) {
	here, there, _ := remoteCore(t)
	cfg := here.Layout.Config()
	now := time.Now()
	add := func(path string, n notifications.Notification, at time.Time) string {
		t.Helper()
		got, err := notifications.Add(path, n, at, notifications.DefaultKeep)
		if err != nil {
			t.Fatal(err)
		}
		return got.ID
	}
	look := add(there.Layout.Notifications(), notifications.Notification{Kind: notifications.KindRun, Title: "look", Body: "now", Acknowledge: true, Routine: "backup", Run: "r1"}, now.Add(-3*time.Minute))
	check := add(there.Layout.Notifications(), notifications.Notification{Kind: notifications.KindRun, Title: "check", Body: "too", Acknowledge: true}, now.Add(-2*time.Minute))
	app := add(there.Layout.Notifications(), notifications.Notification{Kind: notifications.KindApp, Title: "updated"}, now.Add(-time.Minute))
	mine := add(here.Layout.Notifications(), notifications.Notification{Kind: notifications.KindApp, Title: "mine"}, now.Add(-90*time.Second))
	f, _ := notifications.Load(there.Layout.Notifications())
	if err := atomicfile.WriteJSON(here.Layout.RemoteNotifications("homelab"), f.Window()); err != nil {
		t.Fatal(err)
	}
	ids := func(args ...string) string {
		t.Helper()
		list := cliJSON[[]notifications.ListedNotification](t, cfg, append([]string{"notifications", "list"}, args...)...)
		return strings.Join(names(list, func(n notifications.ListedNotification) string { return n.ID }), " ")
	}
	q := func(id string) string { return "homelab:" + id }

	list := cliJSON[[]notifications.ListedNotification](t, cfg, "notifications", "list")
	if got := strings.Join(names(list, func(n notifications.ListedNotification) string { return n.ID }), " "); got != strings.Join([]string{q(check), q(look), q(app), mine}, " ") {
		t.Fatalf("one order across all: %s", got)
	}
	if l := list[1]; l.Remote != "homelab" || l.Routine != "homelab:backup" || l.Run != "homelab:r1" || !l.Waiting || list[3].Remote != "" {
		t.Fatalf("%+v", list)
	}
	if got := ids("--pending"); got != strings.Join([]string{q(look), q(check), mine, q(app)}, " ") {
		t.Fatalf("--pending: %s", got)
	}
	if got := ids("--source", "system", "--remote", "homelab"); got != q(app) {
		t.Fatalf("filtered: %s", got)
	}
	if got := ids("--local"); got != mine {
		t.Fatalf("--local: %s", got)
	}

	if out, err := cli(t, cfg, "notifications", "list", "--before", q(look)); err == nil || !strings.Contains(out, "needs --remote") {
		t.Fatalf("--before across all: %v %s", err, out)
	}
	mine2 := add(here.Layout.Notifications(), notifications.Notification{Kind: notifications.KindApp, Title: "mine too"}, now.Add(-100*time.Second))
	if got := ids("--local", "--before", mine); got != mine2 {
		t.Fatalf("--local --before: %s", got)
	}
	add(there.Layout.Notifications(), notifications.Notification{Kind: notifications.KindApp, Title: "set up", Setup: true}, now.Add(-4*time.Minute))
	if got := ids("--remote", "homelab", "--before", q(check)); got != q(look)+" "+q(app) {
		t.Fatalf("--before asked of the remote: %s", got)
	}
	if out, err := cli(t, cfg, "notifications", "list", "--remote", "homelab", "--before", "nas:x"); err == nil || !strings.Contains(out, "is on nas") {
		t.Fatalf("another remote's ID: %v %s", err, out)
	}
	if out, err := cli(t, cfg, "notifications", "list", "--local", "--before", "nope"); err == nil || !strings.Contains(out, `"nope"`) {
		t.Fatalf("--before one not there: %v %s", err, out)
	}

	if out, err := cli(t, cfg, "notifications", "delivered", q(look), mine); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if got := ids("--pending"); got != q(check)+" "+mine2+" "+q(app) {
		t.Fatalf("delivered here: %s", got)
	}
	if out, err := cli(t, cfg, "notifications", "delivered", q("nope")); err == nil || !strings.Contains(out, q("nope")) {
		t.Fatalf("one not in the snapshot: %v %s", err, out)
	}
	page := cliJSON[[]notifications.ListedNotification](t, cfg, "notifications", "list", "--remote", "homelab", "--before", q(check))
	if len(page) != 2 || page[0].ID != q(look) || page[0].DeliveredAt == nil || page[1].DeliveredAt != nil || page[0].Remote != "homelab" {
		t.Fatalf("a live page, as delivered here: %+v", page)
	}
	if n, _ := notifications.Get(there.Layout.Notifications(), app); n.DeliveredAt != nil {
		t.Fatal("delivered on the remote")
	}

	c := cliJSON[ClickOutput](t, cfg, "notifications", "open", q(look))
	if c.Notification != q(look) || c.Action != "show-run" || c.Routine != "homelab:backup" || c.Run != "homelab:r1" || !c.Acknowledged {
		t.Fatalf("%+v", c)
	}
	acked := cliJSON[AckOutput](t, cfg, "notifications", "ack", q(check), q(app), mine)
	if len(acked.Acknowledged) != 1 || acked.Acknowledged[0].ID != q(check) {
		t.Fatalf("%+v", acked)
	}
	if theirs, _ := notifications.Load(there.Layout.Notifications()); len(theirs.Waiting()) != 0 {
		t.Fatalf("not acknowledged on the remote: %+v", theirs.Waiting())
	}
	waits := add(here.Layout.Notifications(), notifications.Notification{Kind: notifications.KindRun, Title: "waits", Body: "here", Acknowledge: true}, now)
	if out, err := cli(t, cfg, "notifications", "ack", waits, q("nope")); err == nil || !strings.Contains(out, "Acknowledged 1: waits") || !strings.Contains(out, q("nope")) {
		t.Fatalf("a part failing hid what was acknowledged: %v %s", err, out)
	}
	if out, err := cli(t, cfg, "notifications", "ack", "nope", q(check)); err == nil || !strings.Contains(out, `"nope"`) {
		t.Fatalf("%v %s", err, out)
	}

	served := startServe(t, cfg, false)
	if res := served.ask(t, "notifications list", nil); res.ExitCode != 0 || strings.Contains(string(res.Output), "homelab") {
		t.Fatalf("serve gave its remotes' copies: %+v", res)
	}
}

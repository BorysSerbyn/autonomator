//go:build unix

package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
)

func TestRemoteNotifications(t *testing.T) {
	here, there, _ := remoteCore(t)
	cfg := here.Layout.Config()
	now := time.Now()
	look := addNotification(t, there, notifications.Notification{Source: notifications.SourceRun, Title: "look", Body: "now", Acknowledge: true, Routine: "backup", Run: "r1"}, now.Add(-3*time.Minute))
	app := addNotification(t, there, notifications.Notification{Source: notifications.SourceSystem, Title: "updated"}, now.Add(-time.Minute))
	mine := addNotification(t, here, notifications.Notification{Source: notifications.SourceSystem, Title: "mine"}, now.Add(-90*time.Second))
	f, _ := notifications.Load(there.Layout.Notifications())
	must(t, atomicfile.WriteJSON(here.Layout.RemoteNotifications("homelab"), f.Window()))
	ids := func(args ...string) string {
		t.Helper()
		list := cliJSON[[]notifications.ListedNotification](t, cfg, append([]string{"notifications", "list"}, args...)...)
		return strings.Join(names(list, func(n notifications.ListedNotification) string { return n.ID }), " ")
	}
	q := func(id string) string { return "homelab:" + id }

	list := cliJSON[[]notifications.ListedNotification](t, cfg, "notifications", "list")
	if got := strings.Join(names(list, func(n notifications.ListedNotification) string { return n.ID }), " "); got != q(look)+" "+q(app)+" "+mine {
		t.Fatalf("one order across all: %s", got)
	}
	if l := list[0]; l.Remote != "homelab" || l.Routine != "homelab:backup" || l.Run != "homelab:r1" || !l.Waiting {
		t.Fatalf("%+v", l)
	}
	cliFails(t, cfg, "needs --remote", "notifications", "list", "--before", q(look))
	if got := ids("--remote", "homelab", "--before", q(look)); got != q(app) {
		t.Fatalf("--before asked of the remote: %s", got)
	}
	mustCLI(t, cfg, "notifications", "delivered", q(look), mine)
	if got := ids("--pending"); got != q(app) {
		t.Fatalf("delivered here: %s", got)
	}
	if c := cliJSON[engine.ClickOutput](t, cfg, "notifications", "open", q(look)); c.Action != "show-run" || c.Run != "homelab:r1" || !c.Acknowledged {
		t.Fatalf("%+v", c)
	}
	if theirs, _ := notifications.Load(there.Layout.Notifications()); len(theirs.Waiting()) != 0 {
		t.Fatalf("not acknowledged on the remote: %+v", theirs.Waiting())
	}
	waits := addNotification(t, here, notifications.Notification{Source: notifications.SourceRun, Title: "waits", Body: "here", Acknowledge: true}, now)
	if out, err := cli(t, cfg, "notifications", "ack", waits, q("nope")); err == nil || !strings.Contains(out, "Acknowledged 1: waits") || !strings.Contains(out, q("nope")) {
		t.Fatalf("a part failing hid what was acknowledged: %v %s", err, out)
	}
}

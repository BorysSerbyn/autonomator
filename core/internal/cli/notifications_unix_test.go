//go:build unix

package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestRemoteNotifications(t *testing.T) {
	here, there, _ := remoteCore(t)
	cfg := here.Layout.Config()
	now := time.Now()
	look := addNotification(t, there, notifications.Notification{Source: notifications.SourceRun, Title: "look", Body: "now", Acknowledge: true, Hook: "backup", Run: "r1"}, now.Add(-3*time.Minute))
	app := addNotification(t, there, notifications.Notification{Source: notifications.SourceSystem, Title: "updated"}, now.Add(-time.Minute))
	ask := addNotification(t, there, notifications.Notification{Source: notifications.SourceRun, Title: "ask", Body: "now", Acknowledge: true}, now.Add(-4*time.Minute))
	mine := addNotification(t, here, notifications.Notification{Source: notifications.SourceSystem, Title: "mine"}, now.Add(-90*time.Second))
	f, _ := there.Notifications()
	f.Notifications = append(f.Notifications, notifications.Notification{ID: "gone", At: now.Add(-5 * time.Minute), Source: notifications.SourceRun, Title: "gone", Body: "b", Acknowledge: true})
	enginetest.Daemon(t, cfg)
	follow(t, here, f)
	ids := func(args ...string) string {
		t.Helper()
		list := cliJSON[[]notifications.ListedNotification](t, cfg, append([]string{"notifications", "list"}, args...)...)
		return strings.Join(names(list, func(n notifications.ListedNotification) string { return n.ID }), " ")
	}
	q := func(id string) string { return "homelab:" + id }

	list := cliJSON[[]notifications.ListedNotification](t, cfg, "notifications", "list")
	if got := strings.Join(names(list, func(n notifications.ListedNotification) string { return n.ID }), " "); got != q(look)+" "+q(ask)+" "+q("gone")+" "+q(app)+" "+mine {
		t.Fatalf("one order across all: %s", got)
	}
	if l := list[0]; l.Remote != "homelab" || l.Hook != "homelab:backup" || l.Run != "homelab:r1" || !l.Waiting {
		t.Fatalf("%+v", l)
	}
	mustCLI(t, cfg, "notifications", "delivered", q(look), q("pruned"), mine, q("gone"), q(ask))
	if got := ids("--pending"); got != q(app) {
		t.Fatalf("delivered here, one no longer kept among them: %s", got)
	}
	cliFails(t, cfg, "gone", "notifications", "ack", q("gone"), q(ask))
	if got := waitFor(t, func() string { return ids("--waiting") }, q(look)+" "+q("gone")); got != q(look)+" "+q("gone") {
		t.Fatalf("acknowledged here once the remote said so: %s", got)
	}
	if c := cliJSON[engine.ClickOutput](t, cfg, "notifications", "open", q(look)); c.Action != "show-run" || c.Run != "homelab:r1" || !c.Acknowledged {
		t.Fatalf("%+v", c)
	}
	if theirs, _ := there.Notifications(); len(theirs.Waiting()) != 0 {
		t.Fatalf("not acknowledged on the remote: %+v", theirs.Waiting())
	}
	if got := waitFor(t, func() string { return ids("--waiting") }, q("gone")); got != q("gone") {
		t.Fatalf("opened there, still waiting here: %s", got)
	}
	waits := addNotification(t, here, notifications.Notification{Source: notifications.SourceRun, Title: "waits", Body: "here", Acknowledge: true}, now)
	if out, err := cli(t, cfg, "notifications", "ack", waits, q("nope")); err == nil || !strings.Contains(out, "Acknowledged 1: waits") || !strings.Contains(out, q("nope")) {
		t.Fatalf("a part failing hid what was acknowledged: %v %s", err, out)
	}
	must(t, config.SetRemote(cfg, "nas", config.RemoteCore{Destination: "me@nas", Command: product.Command}))
	if out, err := cli(t, cfg, "notifications", "ack", q("nope"), "nas:nope"); err == nil || !strings.Contains(out, q("nope")) || !strings.Contains(out, "nas:nope") {
		t.Fatalf("one remote failing hid another's failure: %v %s", err, out)
	}
}

func TestAcknowledgingAllCoversWhatListWaitingShows(t *testing.T) {
	here, there, _ := remoteCore(t)
	cfg := here.Layout.Config()
	now := time.Now()
	theirs := addNotification(t, there, notifications.Notification{Source: notifications.SourceRun, Title: "theirs", Body: "b", Acknowledge: true}, now.Add(-time.Minute))
	addNotification(t, here, notifications.Notification{Source: notifications.SourceRun, Title: "mine", Body: "b", Acknowledge: true}, now)
	f, _ := there.Notifications()
	enginetest.Daemon(t, cfg)
	follow(t, here, f)
	acked := cliJSON[AckOutput](t, cfg, "notifications", "ack", "--all")
	if got := names(acked.Acknowledged, func(n notifications.Notification) string { return n.Title }); strings.Join(got, " ") != "mine theirs" {
		t.Fatalf("acknowledged %v", got)
	}
	waiting := func() string {
		return strings.Join(names(cliJSON[[]notifications.ListedNotification](t, cfg, "notifications", "list", "--waiting"), func(n notifications.ListedNotification) string { return n.ID }), " ")
	}
	if got := waitFor(t, waiting, ""); got != "" {
		t.Fatalf("still waiting: %s", got)
	}
	if f, _ := there.Notifications(); len(f.Waiting()) != 0 || theirs == "" {
		t.Fatalf("not acknowledged on the remote: %+v", f.Waiting())
	}
}

func follow(t *testing.T, here *engine.App, f *notifications.File) {
	t.Helper()
	must(t, here.ChangeFollowed(engine.Followed{Remote: runstatus.Remote{Name: "homelab", State: runstatus.RemoteConnected}}, f.Notifications...))
}

func waitFor(t *testing.T, got func() string, want string) string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if g := got(); g == want || time.Now().After(deadline) {
			return g
		}
		time.Sleep(50 * time.Millisecond)
	}
}
func TestARemotesWaitingNotificationsCountAmongThoseWaiting(t *testing.T) {
	here, there, _ := remoteCore(t)
	cfg := here.Layout.Config()
	for _, title := range []string{"Ana asked", "Ben asked"} {
		addNotification(t, there, notifications.Notification{Source: notifications.SourceRun, Title: title, Body: "b", Acknowledge: true}, time.Now())
	}
	f, _ := there.Notifications()
	enginetest.Daemon(t, cfg)
	follow(t, here, f)
	if listed := cliJSON[[]notifications.ListedNotification](t, cfg, "notifications", "list", "--waiting"); len(listed) != 2 {
		t.Fatalf("listed waiting: %+v", listed)
	}
	if s := cliJSON[runstatus.Status](t, cfg, "status"); s.PendingAcknowledgements != 2 {
		t.Fatalf("2 wait in Notifications (and Acknowledge All acknowledges them), but the menu, the sidebar and Acknowledge All are told %d wait", s.PendingAcknowledgements)
	}
}

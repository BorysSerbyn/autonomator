//go:build unix

package cli

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestRemoteNotifications(t *testing.T) {
	here, there, _ := remoteCore(t)
	cfg := here.Layout.Config()
	now := time.Now()
	look := addNotification(t, there, notifications.Notification{Source: notifications.SourceRun, Title: "look", Body: "now", Acknowledge: true, Hook: "backup", Run: "r1"}, now.Add(-3*time.Minute))
	app := addNotification(t, there, notifications.Notification{Source: notifications.SourceSystem, Title: "updated"}, now.Add(-time.Minute))
	released := addNotification(t, there, notifications.Notification{Source: notifications.SourceSystem, Title: "new version", Target: runstatus.Target{Action: "show-updates"}}, now.Add(-2*time.Minute))
	ask := addNotification(t, there, notifications.Notification{Source: notifications.SourceRun, Title: "ask", Body: "now", Acknowledge: true, Target: runstatus.Target{Hook: "open-meet"}}, now.Add(-4*time.Minute))
	mine := addNotification(t, here, notifications.Notification{Source: notifications.SourceSystem, Title: "mine"}, now.Add(-90*time.Second))
	f := ok(there.Notifications())(t)
	enginetest.Daemon(t, cfg)
	follow(t, here, f)
	ids := func(args ...string) string {
		t.Helper()
		list := cliJSON[[]notifications.ListedNotification](t, cfg, append([]string{"notifications", "list"}, args...)...)
		return strings.Join(names(list, func(n notifications.ListedNotification) string { return n.ID }), " ")
	}
	q := func(id string) string { return "homelab:" + id }

	list := cliJSON[[]notifications.ListedNotification](t, cfg, "notifications", "list")
	if got := strings.Join(names(list, func(n notifications.ListedNotification) string { return n.ID }), " "); got != q(look)+" "+q(ask)+" "+q(app)+" "+mine+" "+q(released) {
		t.Fatalf("one order across all: %s", got)
	}
	if l := list[0]; l.Remote != "homelab" || l.Hook != "homelab:backup" || l.Run != "homelab:r1" || !l.Waiting {
		t.Fatalf("%+v", l)
	}
	mustCLI(t, cfg, "notifications", "delivered", q(look), q("pruned"), mine, q(ask), q(released))
	if got := ids("--pending"); got != q(app) {
		t.Fatalf("delivered here, one no longer kept among them: %s", got)
	}
	cliFails(t, cfg, "pruned", "notifications", "ack", q("pruned"), q(ask))
	if got := waitFor(t, func() string { return ids("--waiting") }, q(look)); got != q(look) {
		t.Fatalf("acknowledged here once the remote said so: %s", got)
	}
	if c := cliJSON[engine.ClickOutput](t, cfg, "notifications", "open", q(look)); c.Action != "show-run" || c.Run != "homelab:r1" || !c.Acknowledged {
		t.Fatalf("%+v", c)
	}
	for id, action := range map[string]string{q(app): "show-remotes", q(released): "show-updates"} {
		if c := cliJSON[engine.ClickOutput](t, cfg, "notifications", "open", id); c.Notification != id || c.Action != action || c.Remote != "homelab" {
			t.Errorf("want %s: %+v", action, c)
		}
	}
	if theirs, _ := there.Notifications(); len(theirs.Waiting()) != 0 {
		t.Fatalf("not acknowledged on the remote: %+v", theirs.Waiting())
	}
	if got := waitFor(t, func() string { return ids("--waiting") }, ""); got != "" {
		t.Fatalf("opened there, still waiting here: %s", got)
	}
	waits := addNotification(t, here, notifications.Notification{Source: notifications.SourceRun, Title: "waits", Body: "here", Acknowledge: true, Target: runstatus.Target{Hook: "mine"}}, now)
	if out, err := cli(t, cfg, "notifications", "ack", waits, q("nope")); err == nil || !strings.Contains(out, "Acknowledged 1: waits") || !strings.Contains(out, q("nope")) {
		t.Fatalf("a part failing hid what was acknowledged: %v %s", err, out)
	}
	must(t, remote.Write(engine.LayoutOf(cfg).Remotes(), "nas", remote.Address{Destination: "me@nas", Command: product.Command}))
	enginetest.FilesChanged(t, here)
	if out, err := cli(t, cfg, "notifications", "ack", q("nope"), "nas:nope"); err == nil || !strings.Contains(out, q("nope")) || !strings.Contains(out, "nas:nope") {
		t.Fatalf("one remote failing hid another's failure: %v %s", err, out)
	}
}

func TestAcknowledgingAllCoversWhatListWaitingShows(t *testing.T) {
	here, there, _ := remoteCore(t)
	cfg := here.Layout.Config()
	now := time.Now()
	theirs := addNotification(t, there, notifications.Notification{Source: notifications.SourceRun, Title: "theirs", Body: "b", Acknowledge: true, Target: runstatus.Target{Hook: "backup"}}, now.Add(-time.Minute))
	addNotification(t, here, notifications.Notification{Source: notifications.SourceRun, Title: "mine", Body: "b", Acknowledge: true, Target: runstatus.Target{Hook: "mine"}}, now)
	enginetest.Daemon(t, cfg)
	toAcknowledge := func() string {
		s := cliJSON[runstatus.Status](t, cfg, "status", "--detail", "all")
		waiting := slices.DeleteFunc(s.Reaching(), func(why runstatus.Reason) bool { return why.Action != "show-notifications" })
		return strings.Join(names(waiting, func(why runstatus.Reason) string { return why.Node }), " ")
	}
	both := "automation:mine automation:homelab:backup"
	if got := waitFor(t, toAcknowledge, both); got != both {
		t.Fatalf("mine and theirs wait, as list --waiting shows them: status says %q", got)
	}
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

func follow(t *testing.T, here *engine.CommandsOwn, f *notifications.File) {
	t.Helper()
	enginetest.Follow(t, here.Layout.Config(), engine.Followed{Remote: runstatus.Remote{Name: "homelab", State: runstatus.RemoteConnected}}, f.Notifications...)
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

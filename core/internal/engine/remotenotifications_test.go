//go:build unix

package engine

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

func keeping(t *testing.T, a *App) (pass func(map[string]config.RemoteCore)) {
	t.Helper()
	k := newRemoteKeeper(a.Layout)
	k.fetchDelay = 20 * time.Millisecond
	k.changed = func() { _ = a.WriteStatus(time.Now()) }
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); k.stop() })
	pass = func(remotes map[string]config.RemoteCore) { k.sync(ctx, remotes, false) }
	pass(reloaded(t, a).Config.Remotes)
	return pass
}

func snapshot(t *testing.T, a *App) (*notifications.File, bool) {
	t.Helper()
	if _, err := os.Stat(a.Layout.RemoteNotifications("homelab")); os.IsNotExist(err) {
		return &notifications.File{}, false
	}
	f, err := notifications.Load(a.Layout.RemoteNotifications("homelab"))
	if err != nil {
		t.Fatal(err)
	}
	return f, true
}

func ids(list []notifications.Notification) string {
	out := make([]string, len(list))
	for i, n := range list {
		out[i] = n.ID
	}
	return strings.Join(out, " ")
}

func listed(t *testing.T, a *App, pending bool) string {
	t.Helper()
	list, err := reloaded(t, a).ListNotifications([]string{"homelab"}, notifications.Filter{Pending: pending}, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, len(list))
	for i, n := range list {
		out[i] = n.ID
	}
	return strings.Join(out, " ")
}

func mirrors(t *testing.T, here, there *App) func() bool {
	return func() bool {
		copied, ok := snapshot(t, here)
		theirs, err := notifications.Load(there.Layout.Notifications())
		if !ok || err != nil || len(copied.Notifications) != len(theirs.Notifications) {
			return false
		}
		for _, n := range theirs.Notifications {
			i := slices.IndexFunc(copied.Notifications, func(c notifications.Notification) bool { return c.ID == n.ID })
			if i < 0 || copied.Notifications[i].Waiting() != n.Waiting() || copied.Notifications[i].Title != n.Title {
				return false
			}
		}
		return true
	}
}

func notify(t *testing.T, there *App, title string, waits bool, at time.Time) notifications.Notification {
	t.Helper()
	body := ""
	if waits {
		body = "look"
	}
	n, err := there.addRunNotification("nightly", "routines", "r-"+title, pluginapi.Notice{Title: title, Body: body, Acknowledge: waits}, func() time.Time { return at })
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func q(n notifications.Notification) string { return "homelab:" + n.ID }

func TestRemoteNotificationsDelivered(t *testing.T) {
	here, other, there := testApp(t), testApp(t), testApp(t)
	useRemote(t, there)
	gone := []string{here.Layout.RemoteCache("gone"), here.Layout.RemoteNotifications("gone") + ".lock"}
	for _, f := range gone {
		if err := atomicfile.WriteJSON(f, struct{}{}); err != nil {
			t.Fatal(err)
		}
	}
	setRemote(t, other, "me@homelab")
	keeping(t, other)
	setRemote(t, here, "me@homelab")
	pass := keeping(t, here)
	if slices.ContainsFunc(gone, func(f string) bool { _, err := os.Stat(f); return err == nil }) {
		t.Fatal("a removed remote's files were kept")
	}
	waitUntil(t, "both connected", func() bool {
		_, a := statusRemote(t, here)
		_, b := statusRemote(t, other)
		return a != nil && b != nil && a.State == runstatus.RemoteConnected && b.State == runstatus.RemoteConnected
	})
	at := time.Now()
	first := notify(t, there, "first", false, at)
	second := notify(t, there, "second", false, at)
	third := notify(t, there, "third", false, at.Add(time.Millisecond))
	all := q(first) + " " + q(second) + " " + q(third)
	waitUntil(t, "pending on both", func() bool { return listed(t, here, true) == all && listed(t, other, true) == all })

	if err := reloaded(t, here).MarkDelivered([]string{q(first)}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := listed(t, here, true); got != q(second)+" "+q(third) {
		t.Fatalf("one made at the same time still pending: %s", got)
	}
	if got := listed(t, other, true); got != all {
		t.Fatalf("the other client's changed: %s", got)
	}
	if n, _ := notifications.Get(there.Layout.Notifications(), second.ID); n.DeliveredAt != nil {
		t.Fatal("delivered on the remote")
	}
	if err := reloaded(t, here).RemoveRemote("homelab"); err != nil {
		t.Fatal(err)
	}
	setRemote(t, here, "me@homelab")
	pass(reloaded(t, here).Config.Remotes)
	if got := listed(t, here, true); got != q(second)+" "+q(third) {
		t.Fatalf("removed and added again between passes: %s", got)
	}
	pass(nil)
	if _, ok := snapshot(t, here); ok {
		t.Fatal("a pass without it kept its copy")
	}
	pass(reloaded(t, here).Config.Remotes)
	waitUntil(t, "back", mirrors(t, here, there))
	if got := listed(t, here, true); got != "" {
		t.Fatalf("added again, what came before popped up: %s", got)
	}
}

func TestARemoteIsMirrored(t *testing.T) {
	here, there := testApp(t), testApp(t)
	p := useRemote(t, there)
	if err := runstatus.Heartbeat(there.Layout.RunStatus(), time.Now(), time.Hour); err != nil {
		t.Fatal(err)
	}
	there.passNow = func() { _ = there.writeStatus(newGraph(), time.Now()) }
	before := notify(t, there, "before", true, time.Now().Add(-time.Minute))
	old := notify(t, there, "old", false, time.Now().Add(-30*time.Second))
	setSetup(t, there)
	setRemote(t, here, "me@homelab")
	pass := keeping(t, here)

	waitUntil(t, "what it had, on connecting", mirrors(t, here, there))
	if got := listed(t, here, false); got != q(before)+" "+q(old) {
		t.Fatalf("listed: %s", got)
	}
	if got := listed(t, here, true); got != "" {
		t.Fatalf("made before the session, they don't pop up: %s", got)
	}
	waitUntil(t, "the counts and rows", func() bool {
		_, r := statusRemote(t, here)
		return r.Notifications == 2 && r.NotificationsWaiting == 1 && r.State == runstatus.RemoteConnected && r.RowsRevision == 1
	})
	if _, r := statusRemote(t, here); !r.SchedulerAlive || r.Health == runstatus.HealthError || r.NotificationsRevision != 1 {
		t.Fatalf("connected, its replay kept at once: %+v", r)
	}

	rows := p.ask("automations list")
	p.setRows("doctor", `{"ok":false,"findings":[{"area":"scheduler","subject":"setup","problem":"Sign in","fix":"autono setup"}]}`)
	setSetup(t, there, "Sign in")
	waitUntil(t, "its red", func() bool {
		s, r := statusRemote(t, here)
		return r.Health == runstatus.HealthError && s.Health == runstatus.HealthError && fromRemote(s) && p.ask("automations list") > rows
	})
	s, r := statusRemote(t, here)
	if r.RowsRevision != 1 {
		t.Fatalf("unchanged rows bumped the revision: %+v", r)
	}
	if found := reloaded(t, here).remoteFindings(context.Background(), s.Remotes); len(found) != 1 || found[0].Subject != "homelab:setup" || found[0].Fix != "on homelab: autono setup" {
		t.Fatalf("its doctor: %+v", found)
	}

	p.setRows("automations list", `[{"name":"nightly"},{"name":"backup"}]`)
	p.setRows("streams list", "!")
	setSetup(t, there, "again")
	waitUntil(t, "the new rows, despite a list refused", func() bool {
		_, r := statusRemote(t, here)
		return r.RowsRevision == 2 && strings.Contains(r.Problem, "streams list failed: refused")
	})
	if c := readCache(t, here, "homelab"); compact(c.Rows["streams"]) != `[]` {
		t.Fatalf("the refused list's last rows were lost: %+v", c.Rows)
	}
	p.setRows("streams list", `[]`)
	setSetup(t, there)
	waitUntil(t, "the problem cleared", func() bool {
		_, r := statusRemote(t, here)
		return r.Problem == "" && r.RowsRevision == 2
	})

	after := notify(t, there, "after", false, time.Now())
	waitUntil(t, "one made in the session", mirrors(t, here, there))
	if got := listed(t, here, true); got != q(after) {
		t.Fatalf("made in the session, it's pending: %s", got)
	}
	if _, err := there.Acknowledge([]string{before.ID}, false, time.Now()); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "acknowledged there", func() bool {
		_, r := statusRemote(t, here)
		return mirrors(t, here, there)() && r.NotificationsWaiting == 0
	})
	if got := listed(t, here, true); got != q(after) {
		t.Fatalf("an acknowledgement popped one up again: %s", got)
	}

	p.drop()
	missed := notify(t, there, "missed", true, time.Now())
	waitUntil(t, "back on reconnecting", func() bool {
		f, _ := snapshot(t, here)
		return strings.Contains(ids(f.Notifications), missed.ID)
	})
	if got := listed(t, here, true); got != q(after) {
		t.Fatalf("what came while disconnected popped up: %s", got)
	}
	waitUntil(t, "one missed still waits", func() bool {
		s, _ := statusRemote(t, here)
		return slices.ContainsFunc(s.Reasons, func(r runstatus.Reason) bool { return r.Remote == "homelab" && r.Action == "show-notifications" })
	})

	setRemote(t, here, "me@moved")
	pass(reloaded(t, here).Config.Remotes)
	waitUntil(t, "moved, unreachable", func() bool {
		s, r := statusRemote(t, here)
		return r != nil && r.State == runstatus.RemoteUnreachable && s.Health == runstatus.HealthError && fromRemote(s)
	})
	s, r = statusRemote(t, here)
	if c := readCache(t, here, "homelab"); r.LastSeen == nil || r.Problem == "" || c.State != runstatus.RemoteUnreachable || len(c.Rows["automations"]) == 0 {
		t.Fatalf("the cache lost its last rows: %+v %+v", r, c)
	}
	if got := listed(t, here, false); !strings.Contains(got, q(old)) || !strings.Contains(got, q(missed)) {
		t.Fatalf("unreachable, it lost what it had: %s", got)
	}
	if found := reloaded(t, here).remoteFindings(context.Background(), s.Remotes); len(found) != 1 || found[0].Subject != "homelab" || !strings.Contains(found[0].Fix, "me@moved") {
		t.Fatalf("%+v", found)
	}
}

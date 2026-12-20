//go:build unix

package engine

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

func snapshot(t *testing.T, a *App) (*notifications.File, bool) {
	t.Helper()
	n := a.graph.remoteNode("homelab")
	if n == nil {
		return &notifications.File{}, false
	}
	f := n.notes()
	return f, len(f.Notifications) > 0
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
		theirs, err := there.Notifications()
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
	setRemote(t, other, "me@homelab")
	following(t, other)
	setRemote(t, here, "me@homelab")
	pass := following(t, here)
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
	if n, _ := ok(there.Notifications())(t).Get(second.ID); n.DeliveredAt != nil {
		t.Fatal("delivered on the remote")
	}
	if err := reloaded(t, here).RemoveRemote("homelab"); err != nil {
		t.Fatal(err)
	}
	setRemote(t, here, "me@homelab")
	pass()
	if got := listed(t, here, true); got != q(second)+" "+q(third) {
		t.Fatalf("removed and added again between passes: %s", got)
	}
	if err := reloaded(t, here).RemoveRemote("homelab"); err != nil {
		t.Fatal(err)
	}
	pass()
	if _, ok := snapshot(t, here); ok {
		t.Fatal("a pass without it kept what it published")
	}
	setRemote(t, here, "me@homelab")
	pass()
	waitUntil(t, "back", mirrors(t, here, there))
	if got := listed(t, here, true); got != "" {
		t.Fatalf("added again, what came before popped up: %s", got)
	}
}

func TestARemoteIsFollowed(t *testing.T) {
	here, there := testApp(t), testApp(t)
	p := useRemote(t, there)
	before := notify(t, there, "before", true, time.Now().Add(-time.Minute))
	old := notify(t, there, "old", false, time.Now().Add(-30*time.Second))
	setSetup(p)
	setRemote(t, here, "me@homelab")
	pass := following(t, here)

	waitUntil(t, "what it had, on connecting", mirrors(t, here, there))
	if got := listed(t, here, false); got != q(before)+" "+q(old) {
		t.Fatalf("listed: %s", got)
	}
	if got := listed(t, here, true); got != "" {
		t.Fatalf("made before the session, they don't pop up: %s", got)
	}
	waitUntil(t, "its status and rows", func() bool {
		s, r := statusRemote(t, here)
		return r != nil && r.State == runstatus.RemoteConnected && compact(followed(here).Rows["automations"]) == `[{"name":"nightly"}]` &&
			slices.ContainsFunc(s.Entries, func(e runstatus.Entry) bool { return e.Name == "homelab:nightly" && e.Remote == "homelab" })
	})
	if s, _ := statusRemote(t, here); fromRemote(s) {
		t.Fatalf("connected and well, it's red: %+v", s)
	}

	setSetup(p, "Sign in")
	waitUntil(t, "its red", func() bool {
		s, _ := statusRemote(t, here)
		return s.Health == runstatus.HealthError && fromRemote(s)
	})
	if own, err := here.graph.status(time.Now(), StatusQuery{Own: true}); err != nil || own.Health == runstatus.HealthError || fromRemote(own) || own.Remotes != nil ||
		slices.ContainsFunc(own.Entries, func(e runstatus.Entry) bool { return e.Remote != "" }) {
		t.Fatalf("its own status, which it serves, has its remote's: %+v, %v", own, err)
	}

	p.setRows("automations list", `[{"name":"nightly"},{"name":"backup"}]`)
	p.setRows("streams list", "!")
	setSetup(p, "again")
	waitUntil(t, "its status, its rows kept while a list is refused", func() bool {
		s, _ := statusRemote(t, here)
		return slices.ContainsFunc(s.Reasons, func(r runstatus.Reason) bool { return strings.HasSuffix(r.Text, "again") })
	})
	if got := compact(followed(here).Rows["automations"]); got != `[{"name":"nightly"}]` {
		t.Fatalf("half the lists were published: %s", got)
	}
	p.setRows("streams list", `[]`)
	setSetup(p)
	waitUntil(t, "the new rows", func() bool {
		return compact(followed(here).Rows["automations"]) == `[{"name":"nightly"},{"name":"backup"}]`
	})

	after := notify(t, there, "after", false, time.Now())
	waitUntil(t, "one made in the session", mirrors(t, here, there))
	if got := listed(t, here, true); got != q(after) {
		t.Fatalf("made in the session, it's pending: %s", got)
	}
	if _, err := there.Acknowledge([]string{before.ID}, false, time.Now()); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "acknowledged there", mirrors(t, here, there))
	if got := listed(t, here, true); got != q(after) {
		t.Fatalf("an acknowledgement popped one up again: %s", got)
	}

	reset := notify(t, there, "reset", true, time.Now())
	waitUntil(t, "one to lose", mirrors(t, here, there))
	if err := there.graph.loop.apply(changing(func(g *graph) error {
		for _, n := range g.allNotes() {
			_ = n.change(func(f *notifications.File) error {
				f.Notifications = slices.DeleteFunc(f.Notifications, func(n notifications.Notification) bool { return n.ID == reset.ID })
				return nil
			})
		}
		return nil
	})); err != nil {
		t.Fatal(err)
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
	if f, _ := snapshot(t, here); strings.Contains(ids(f.Notifications), reset.ID) || judgedStatus(t, here, time.Now()).PendingAcknowledgements != 1 {
		t.Fatalf("one the remote no longer keeps still waits here: %s", ids(f.Notifications))
	}
	if own, err := here.graph.status(time.Now(), StatusQuery{Own: true}); err != nil || own.PendingAcknowledgements != 0 {
		t.Fatalf("what it serves counts its remote's waiting notifications: %+v, %v", own, err)
	}

	setRemote(t, here, "me@moved")
	pass()
	waitUntil(t, "moved, unreachable", func() bool {
		s, r := statusRemote(t, here)
		return r != nil && r.State == runstatus.RemoteUnreachable && s.Health == runstatus.HealthError && fromRemote(s)
	})
	if s, _ := statusRemote(t, here); !slices.ContainsFunc(s.Reasons, func(r runstatus.Reason) bool { return r.Remote == "homelab" && strings.Contains(r.Fix, "me@moved") }) {
		t.Fatalf("%+v", s.Reasons)
	}
}

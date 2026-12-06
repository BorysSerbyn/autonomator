//go:build unix

package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

func keeping(t *testing.T, a *App) (pass func(map[string]config.RemoteCore)) {
	t.Helper()
	k := newRemoteKeeper(a.Layout)
	k.fetchDelay = 20 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); k.stop() })
	pass = func(remotes map[string]config.RemoteCore) { k.sync(ctx, remotes) }
	pass(reloaded(t, a).Config.Remotes)
	return pass
}

func snapshot(t *testing.T, a *App) (notifications.Window, bool) {
	t.Helper()
	b, err := os.ReadFile(a.Layout.RemoteNotifications("homelab"))
	if os.IsNotExist(err) {
		return notifications.Window{}, false
	}
	var w notifications.Window
	if err == nil {
		err = json.Unmarshal(b, &w)
	}
	if err != nil {
		t.Fatal(err)
	}
	return w, true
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

func theirWindow(t *testing.T, there *App) notifications.Window {
	t.Helper()
	f, err := notifications.Load(there.Layout.Notifications())
	if err != nil {
		t.Fatal(err)
	}
	f.Notifications = slices.DeleteFunc(f.Notifications, func(n notifications.Notification) bool { return n.Setup })
	return f.Window()
}

func mirrors(t *testing.T, here, there *App) func() bool {
	return func() bool {
		w, ok := snapshot(t, here)
		want := theirWindow(t, there)
		got, _ := json.Marshal(w)
		is, _ := json.Marshal(want)
		return ok && string(got) == string(is)
	}
}

func notify(t *testing.T, there *App, title string, waits bool, at time.Time) notifications.Notification {
	t.Helper()
	body := ""
	if waits {
		body = "look"
	}
	n, err := addRunNotification(there.Layout, "nightly", false, "r-"+title, pluginapi.Notice{Title: title, Body: body, Acknowledge: waits}, at)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func q(n notifications.Notification) string { return "homelab:" + n.ID }

// The snapshot is the remote's window, replaced whole on connecting, on a
// notification event and when its waiting count changes, and nothing else;
// it's deleted when the session drops or a fetch fails, and back, with the
// mark at the session's start, after the next fetch.
func TestRemoteNotificationsMirror(t *testing.T) {
	here, there := testApp(t), testApp(t)
	p := useRemote(t, there)
	if err := runstatus.Heartbeat(there.Layout.RunStatus(), time.Now(), time.Hour); err != nil {
		t.Fatal(err)
	}
	before := notify(t, there, "before", true, time.Now().Add(-time.Minute))
	old := notify(t, there, "old", false, time.Now().Add(-30*time.Second))
	setRemote(t, here, "me@homelab")
	keeping(t, here)

	waitUntil(t, "the window on connecting", mirrors(t, here, there))
	if got := listed(t, here, false); got != q(before)+" "+q(old) {
		t.Fatalf("listed: %s", got)
	}
	if got := listed(t, here, true); got != "" {
		t.Fatalf("made before the session, they don't pop up: %s", got)
	}
	waitUntil(t, "the counts", func() bool {
		_, r := statusRemote(t, here)
		return r.Notifications == 2 && r.NotificationsWaiting == 1 && r.NotificationsRevision == 1
	})

	asked := p.ask(remote.WindowCommand)
	setSetup(t, there, "Sign in")
	waitUntil(t, "a status change", func() bool {
		c := readCache(t, here, "homelab")
		return c.Status != nil && len(c.Status.SetupLeft) == 1
	})
	time.Sleep(200 * time.Millisecond)
	if n := p.ask(remote.WindowCommand); n != asked {
		t.Fatalf("fetched again on a status change, or a ping: %d, then %d", asked, n)
	}
	setSetup(t, there)

	after := notify(t, there, "after", false, time.Now())
	waitUntil(t, "replaced on a notification event", mirrors(t, here, there))
	if got := listed(t, here, true); got != q(after) {
		t.Fatalf("made in the session, it's pending: %s", got)
	}

	if _, err := there.Acknowledge([]string{before.ID}, false, time.Now()); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "replaced on an acknowledgement", func() bool {
		w, _ := snapshot(t, here)
		return mirrors(t, here, there)() && w.Waiting == 0
	})

	f, _ := notifications.Load(there.Layout.Notifications())
	f.Notifications = slices.DeleteFunc(f.Notifications, func(n notifications.Notification) bool { return n.ID == old.ID })
	if err := atomicfile.WriteJSON(there.Layout.Notifications(), f); err != nil {
		t.Fatal(err)
	}
	again := notify(t, there, "again", false, time.Now())
	waitUntil(t, "never merged", func() bool {
		w, _ := snapshot(t, here)
		return mirrors(t, here, there)() && !strings.Contains(ids(w.Notifications), old.ID) && strings.Contains(ids(w.Notifications), again.ID)
	})

	if err := os.WriteFile(there.Layout.Notifications(), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "deleted when a fetch fails", func() bool {
		_, ok := snapshot(t, here)
		_, r := statusRemote(t, here)
		return !ok && r.Notifications == 0 && strings.Contains(r.Problem, remote.WindowCommand)
	})
	if got := listed(t, here, false); got != "" {
		t.Fatalf("listed while deleted: %s", got)
	}
	if got := listed(t, here, true); got != "" {
		t.Fatalf("pending while deleted: %s", got)
	}
	if _, r := statusRemote(t, here); r.State != runstatus.RemoteConnected {
		t.Fatalf("a failed fetch: %+v", r)
	}
	if err := atomicfile.WriteJSON(there.Layout.Notifications(), f); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "back after the next fetch", mirrors(t, here, there))
	if got := listed(t, here, true); got != q(after) {
		t.Fatalf("back, still pending from the session's start: %s", got)
	}

	p.kill()
	waitUntil(t, "deleted when the session drops", func() bool {
		_, ok := snapshot(t, here)
		_, r := statusRemote(t, here)
		return !ok && r.State == runstatus.RemoteUnreachable
	})
	if got := listed(t, here, false); got != "" {
		t.Fatalf("listed while unreachable: %s", got)
	}
	missed := notify(t, there, "missed", true, time.Now())
	time.Sleep(10 * time.Millisecond)
	p.revive()
	waitUntil(t, "back on reconnecting", func() bool {
		w, _ := snapshot(t, here)
		return mirrors(t, here, there)() && strings.Contains(ids(w.Notifications), missed.ID)
	})
	if got := listed(t, here, true); got != "" {
		t.Fatalf("what was missed while unreachable popped up: %s", got)
	}
	waitUntil(t, "one missed still waits", func() bool {
		s, _ := statusRemote(t, here)
		return slices.ContainsFunc(s.Reasons, func(r runstatus.Reason) bool { return r.Remote == "homelab" && r.Acknowledge })
	})
}

// Each client keeps what it delivered of a remote's; a remote removed and
// added again between two passes keeps its snapshot; a pass without it drops
// it, and its stray files.
func TestRemoteNotificationsDelivered(t *testing.T) {
	here, other, there := testApp(t), testApp(t), testApp(t)
	useRemote(t, there)
	gone := []string{here.Layout.RemoteCache("gone"), here.Layout.RemoteNotifications("gone") + ".lock", here.Layout.RemoteShown("gone")}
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
		_, a := snapshot(t, here)
		_, b := snapshot(t, other)
		return a && b
	})
	at := time.Now()
	first := notify(t, there, "first", false, at)
	second := notify(t, there, "second", false, at)
	third := notify(t, there, "third", false, at.Add(time.Millisecond))
	all := q(first) + " " + q(second) + " " + q(third)
	waitUntil(t, "pending on both", func() bool { return listed(t, here, true) == all && listed(t, other, true) == all })

	if err := reloaded(t, here).MarkDelivered([]string{q(third)}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := listed(t, here, true); got != q(first)+" "+q(second) {
		t.Fatalf("a newer one delivered, the older still pending: %s", got)
	}
	if err := reloaded(t, here).MarkDelivered([]string{q(first)}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := listed(t, here, true); got != q(second) {
		t.Fatalf("one made at the same time still pending: %s", got)
	}
	if got := listed(t, other, true); got != all {
		t.Fatalf("the other client's changed: %s", got)
	}
	if err := reloaded(t, other).MarkDelivered([]string{q(second), "homelab:nope"}, time.Now()); err == nil || !strings.Contains(err.Error(), "homelab:nope") {
		t.Fatalf("an ID not in the snapshot: %v", err)
	}
	local := notify(t, other, "local", false, at)
	if err := reloaded(t, other).MarkDelivered([]string{local.ID, q(second), "zz:nope"}, time.Now()); err == nil || !strings.Contains(err.Error(), `no remote "zz"`) {
		t.Fatalf("an ID on no remote: %v", err)
	}
	if n, _ := notifications.Get(other.Layout.Notifications(), local.ID); n.DeliveredAt != nil {
		t.Fatal("a refused delivery delivered a local one")
	}
	if got := listed(t, other, true); got != all {
		t.Fatalf("a refused delivery delivered: %s", got)
	}
	if n, _ := notifications.Get(there.Layout.Notifications(), second.ID); n.DeliveredAt != nil {
		t.Fatal("delivered on the remote")
	}
	list, _ := reloaded(t, here).ListNotifications([]string{"homelab"}, notifications.Filter{}, 0)
	for _, n := range list {
		if (n.DeliveredAt != nil) != (n.ID != q(second)) || (n.DeliveredAt != nil && n.DeliveredAt.Before(at)) {
			t.Fatalf("delivered here, when it was: %+v", n)
		}
	}

	if err := os.WriteFile(here.Layout.RemoteShown("homelab"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := listed(t, here, true); got != all {
		t.Fatalf("an unreadable shown file: %s", got)
	}
	if err := reloaded(t, here).MarkDelivered([]string{q(first), q(third)}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := listed(t, here, true); got != q(second) {
		t.Fatalf("delivered over an unreadable shown file: %s", got)
	}

	if err := reloaded(t, here).RemoveRemote("homelab"); err != nil {
		t.Fatal(err)
	}
	setRemote(t, here, "me@homelab")
	pass(reloaded(t, here).Config.Remotes)
	if got := listed(t, here, true); got != q(second) {
		t.Fatalf("removed and added again between passes: %s", got)
	}
	pass(nil)
	if _, ok := snapshot(t, here); ok {
		t.Fatal("a pass without it kept its snapshot")
	}
	pass(reloaded(t, here).Config.Remotes)
	waitUntil(t, "back", mirrors(t, here, there))
	if got := listed(t, here, true); got != "" {
		t.Fatalf("added again, what it had already popped up: %s", got)
	}
}

// More than the window on the remote: the snapshot has the newest 50 and the
// oldest 50 waiting, the counts say how many there are, and with a gap it's
// listed up to the gap.
func TestRemoteNotificationsWindow(t *testing.T) {
	here, there := testApp(t), testApp(t)
	useRemote(t, there)
	t0 := time.Now().Add(-time.Hour)
	f := notifications.File{SchemaVersion: notifications.SchemaVersion}
	for i := range 160 {
		f.Notifications = append(f.Notifications, notifications.Notification{ID: fmt.Sprintf("n%03d", i), At: t0.Add(time.Duration(i) * time.Second),
			Kind: notifications.KindRun, Title: "t", Body: "b", Acknowledge: i%2 == 0})
	}
	if err := atomicfile.WriteJSON(there.Layout.Notifications(), f); err != nil {
		t.Fatal(err)
	}
	setRemote(t, here, "me@homelab")
	keeping(t, here)
	waitUntil(t, "the window", mirrors(t, here, there))
	w, _ := snapshot(t, here)
	if len(w.Notifications) != 100 || w.Count != 160 || w.Waiting != 80 || w.Notifications[0].ID != "n000" || w.Notifications[99].ID != "n159" {
		t.Fatalf("%d in it, counts %d %d, from %s", len(w.Notifications), w.Count, w.Waiting, w.Notifications[0].ID)
	}
	waitUntil(t, "the counts", func() bool {
		_, r := statusRemote(t, here)
		return r.Notifications == 160 && r.NotificationsWaiting == 80
	})
	list, _ := reloaded(t, here).ListNotifications([]string{"homelab"}, notifications.Filter{}, 0)
	if len(list) != 25 || list[0].ID != "homelab:n158" || list[24].ID != "homelab:n110" {
		t.Fatalf("up to the gap: %d, %s to %s", len(list), list[0].ID, list[len(list)-1].ID)
	}
}

// A read-only session has no notifications to mirror: none is asked for.
func TestRemoteNotificationsReadOnly(t *testing.T) {
	here, there := testApp(t), testApp(t)
	p := useRemote(t, there)
	p.readOnly = true
	notify(t, there, "waits", true, time.Now())
	setRemote(t, here, "me@homelab")
	keeping(t, here)
	waitUntil(t, "its rows", func() bool {
		_, r := statusRemote(t, here)
		return r != nil && r.RowsRevision == 1
	})
	if _, ok := snapshot(t, here); ok || p.ask(remote.WindowCommand) != 0 {
		t.Fatal("asked a read-only session for its notifications")
	}
	if _, r := statusRemote(t, here); r.Problem != "" {
		t.Fatalf("%+v", r)
	}
}

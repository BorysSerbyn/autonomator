//go:build unix

package engine

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

func remoteCopy(t *testing.T, a *App, id string) *notifications.Notification {
	t.Helper()
	n, err := notifications.Get(a.Layout.RemoteNotifications("homelab"), id)
	if err != nil {
		return nil
	}
	return &n
}

func TestDaemonCopiesRemoteNotifications(t *testing.T) {
	here, other, there := testApp(t), testApp(t), testApp(t)
	p := useRemote(t, there)
	for _, f := range []string{here.Layout.RemoteCache("gone"), here.Layout.RemoteNotifications("gone")} {
		if err := atomicfile.WriteJSON(f, struct{}{}); err != nil {
			t.Fatal(err)
		}
	}
	before, err := addRunNotification(there.Layout, "nightly", false, "r1", pluginapi.Notice{Title: "before", Body: "look", Acknowledge: true}, time.Now().Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	setup, err := addNotification(there.Layout, setupNotification([]string{"Model backend"}), time.Now().Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []*App{here, other} {
		setRemote(t, a, "me@homelab")
		runDaemon(t, a)
	}

	waitUntil(t, "a removed remote's files swept", func() bool {
		_, cache := os.Stat(here.Layout.RemoteCache("gone"))
		_, notes := os.Stat(here.Layout.RemoteNotifications("gone"))
		return os.IsNotExist(cache) && os.IsNotExist(notes)
	})
	waitUntil(t, "caught up", func() bool { return remoteCopy(t, here, before.ID) != nil && remoteCopy(t, other, before.ID) != nil })
	if remoteCopy(t, here, setup.ID) != nil {
		t.Fatal("a remote's setup notification was copied")
	}
	if n := remoteCopy(t, here, before.ID); n.DeliveredAt == nil || n.Run != "r1" || n.Title != "before" || !n.Waiting() {
		t.Fatalf("one made while no session showed it: %+v", n)
	}

	after, err := addRunNotification(there.Layout, "nightly", false, "r2", pluginapi.Notice{Title: "after"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the event", func() bool { return remoteCopy(t, here, after.ID) != nil && remoteCopy(t, other, after.ID) != nil })
	if n := remoteCopy(t, here, after.ID); n.DeliveredAt != nil {
		t.Fatalf("one made during the session came delivered: %+v", n)
	}
	waitUntil(t, "the revision bumped", func() bool {
		_, r := statusRemote(t, here)
		return r.NotificationsRevision >= 2
	})

	if err := reloaded(t, here).MarkDelivered([]string{"homelab:" + after.ID}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if remoteCopy(t, here, after.ID).DeliveredAt == nil || remoteCopy(t, other, after.ID).DeliveredAt != nil {
		t.Fatal("each client delivers its own copy")
	}
	if n, _ := notifications.Get(there.Layout.Notifications(), after.ID); n.DeliveredAt != nil {
		t.Fatal("delivered on the remote")
	}

	if _, err := there.Acknowledge([]string{before.ID}, false, time.Now()); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "acknowledged from the remote", func() bool {
		return !remoteCopy(t, here, before.ID).Waiting() && !remoteCopy(t, other, before.ID).Waiting()
	})

	again, err := addRunNotification(there.Layout, "nightly", false, "r3", pluginapi.Notice{Title: "again", Body: "look", Acknowledge: true}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the new one", func() bool { return remoteCopy(t, here, again.ID) != nil })
	p.kill()
	waitUntil(t, "unreachable", func() bool {
		_, r := statusRemote(t, here)
		return r.State == runstatus.RemoteUnreachable
	})
	if _, err := there.Acknowledge([]string{again.ID}, false, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := atomicfile.WriteJSON(there.Layout.Notifications(), notifications.File{SchemaVersion: notifications.SchemaVersion}); err != nil {
		t.Fatal(err)
	}
	p.revive()
	waitUntil(t, "acknowledged and pruned while away, settled on reconnecting", func() bool { return !remoteCopy(t, here, again.ID).Waiting() })
}

// Removing a remote leaves what was kept of it to the scheduler: removed and
// added again between two of its passes, it keeps its copies; a pass without
// it drops them (stray lock files too), and one with it catches up again.
func TestRemoveAndAddAgain(t *testing.T) {
	here, there := testApp(t), testApp(t)
	useRemote(t, there)
	n, err := addRunNotification(there.Layout, "nightly", false, "r1", pluginapi.Notice{Title: "n"}, time.Now().Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	stray := here.Layout.RemoteNotifications("gone") + ".lock"
	if err := atomicfile.Write(stray, nil); err != nil {
		t.Fatal(err)
	}
	setRemote(t, here, "me@homelab")
	with := reloaded(t, here).Config.Remotes
	k := newRemoteKeeper(here.Layout)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); k.stop() })

	k.sync(ctx, with)
	waitUntil(t, "caught up", func() bool { return remoteCopy(t, here, n.ID) != nil })
	if _, err := os.Stat(stray); !os.IsNotExist(err) {
		t.Fatalf("a stray lock file was kept: %v", err)
	}
	if err := reloaded(t, here).RemoveRemote("homelab"); err != nil {
		t.Fatal(err)
	}
	if remoteCopy(t, here, n.ID) == nil {
		t.Fatal("remotes remove dropped the copies itself")
	}
	setRemote(t, here, "me@homelab")
	k.sync(ctx, reloaded(t, here).Config.Remotes)
	if remoteCopy(t, here, n.ID) == nil {
		t.Fatal("removed and added again between passes, the copies went")
	}
	k.sync(ctx, nil)
	if _, err := os.Stat(here.Layout.RemoteNotifications("homelab")); !os.IsNotExist(err) {
		t.Fatalf("a pass without it kept its copies: %v", err)
	}
	k.sync(ctx, with)
	waitUntil(t, "caught up again", func() bool { return remoteCopy(t, here, n.ID) != nil })
}

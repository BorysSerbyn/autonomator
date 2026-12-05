//go:build unix

package engine

import (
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
	if n := remoteCopy(t, here, before.ID); n.DeliveredAt == nil || n.Run != "r1" || n.Title != "before" || !n.Waiting() {
		t.Fatalf("one made while no session showed it: %+v", n)
	}
	if err := reloaded(t, here).RemoveRemote("homelab"); err != nil {
		t.Fatal(err)
	}
	setRemote(t, here, "me@homelab")
	time.Sleep(300 * time.Millisecond)
	waitUntil(t, "removed and added again at once, still caught up", func() bool { return remoteCopy(t, here, before.ID) != nil })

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

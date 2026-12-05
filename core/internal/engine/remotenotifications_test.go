//go:build unix

package engine

import (
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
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
	useRemote(t, there)
	before, err := addRunNotification(there.Layout, "nightly", false, "r1", pluginapi.Notice{Title: "before", Body: "look", Acknowledge: true}, time.Now().Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []*App{here, other} {
		setRemote(t, a, "me@homelab")
		runDaemon(t, a)
	}

	waitUntil(t, "caught up", func() bool { return remoteCopy(t, here, before.ID) != nil && remoteCopy(t, other, before.ID) != nil })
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
}

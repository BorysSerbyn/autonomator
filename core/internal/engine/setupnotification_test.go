package engine

import (
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

// Setup with steps left is told once when the daemon starts, and again only
// when a step is added (or comes back), not on every pass; only the latest
// is kept, and none once it's done, even by another daemon.
func TestSetupNotification(t *testing.T) {
	a := testApp(t)
	n := &setupNotifier{}
	now := time.Now()
	told := func() []notifications.Notification {
		t.Helper()
		f, err := notifications.Load(a.Layout.Notifications())
		if err != nil {
			t.Fatal(err)
		}
		return f.Notifications
	}
	passes := []struct {
		left []string
		want int // notifications so far
	}{
		{nil, 0},                                    // set up: nothing to tell
		{[]string{"Model backend"}, 1},              // started with a step left
		{[]string{"Model backend"}, 1},              // the same step: told already
		{[]string{"Model backend", "Turn on r"}, 1}, // a new routine to turn on, replacing it
		{[]string{"Turn on r"}, 1},                  // one done
		{nil, 0},                                    // all done
		{[]string{"Turn on r"}, 1},                  // back again
	}
	for i, p := range passes {
		n.record(a, p.left, now)
		if got := told(); len(got) != p.want {
			t.Fatalf("pass %d (%v): %d notifications, want %d", i, p.left, len(got), p.want)
		}
	}
	last := told()[0]
	if last.Kind != notifications.KindApp || !last.Setup || last.Body != "Still to do: Turn on r" {
		t.Fatalf("notification: %+v", last)
	}
	if _, err := addRunNotification(a.Layout, "r", false, "r1", pluginapi.Notice{Title: "kept"}, now); err != nil {
		t.Fatal(err)
	}
	(&setupNotifier{}).record(a, []string{"Turn on r"}, now)
	if got := told(); len(got) != 2 {
		t.Fatalf("a restarted daemon added a second setup notification: %+v", got)
	}
	(&setupNotifier{}).record(a, nil, now)
	if got := told(); len(got) != 1 || got[0].Setup {
		t.Fatalf("a daemon starting with setup done: %+v", got)
	}
}

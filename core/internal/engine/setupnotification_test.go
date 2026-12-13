package engine

import (
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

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
		want int
	}{
		{nil, 0},
		{[]string{"Model backend"}, 1},
		{[]string{"Model backend"}, 1},
		{[]string{"Model backend", "Turn on r"}, 1},
		{[]string{"Turn on r"}, 1},
		{nil, 0},
		{[]string{"Turn on r"}, 1},
	}
	for i, p := range passes {
		n.record(a, p.left, now)
		if got := told(); len(got) != p.want {
			t.Fatalf("pass %d (%v): %d notifications, want %d", i, p.left, len(got), p.want)
		}
	}
	last := told()[0]
	if last.Source != notifications.SourceSystem || last.Action != "show-setup" || last.Body != "Still to do: Turn on r" {
		t.Fatalf("notification: %+v", last)
	}
	if _, err := addRunNotification(a.Layout, "r", "routines", "r1", pluginapi.Notice{Title: "kept"}, now); err != nil {
		t.Fatal(err)
	}
	(&setupNotifier{}).record(a, []string{"Turn on r"}, now)
	if got := told(); len(got) != 2 {
		t.Fatalf("a restarted daemon added a second setup notification: %+v", got)
	}
	(&setupNotifier{}).record(a, nil, now)
	if got := told(); len(got) != 1 || got[0].Action == "show-setup" {
		t.Fatalf("a daemon starting with setup done: %+v", got)
	}
}

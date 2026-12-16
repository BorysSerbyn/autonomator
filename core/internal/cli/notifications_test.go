package cli

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/cli/internal/browser"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func addNotification(t *testing.T, a *engine.App, n notifications.Notification, at time.Time) string {
	t.Helper()
	return ok(notifications.Add(a.Layout.Notifications(), n, func() time.Time { return at }, notifications.DefaultKeep))(t).ID
}

func TestNotificationClick(t *testing.T) {
	var opened []string
	swap(t, &browser.Open, func(target string) error { opened = append(opened, target); return nil })
	a := enginetest.Fixture(t, map[string]string{"r": "queue"}, nil)
	cfg := a.Layout.Config()
	now := time.Now()
	for _, c := range []struct {
		n    notifications.Notification
		want engine.ClickOutput
	}{
		{notifications.Notification{Source: notifications.SourceSystem, Title: "r failed", Target: runstatus.Target{Hook: "r", Run: "r/1"}}, engine.ClickOutput{Target: runstatus.Target{Action: "show-run", Hook: "r", Run: "r/1", Command: []string{"runs", "show", "r/1"}}}},
		{notifications.Notification{Source: notifications.SourceSystem, Title: "h can't run", Target: runstatus.Target{Hook: "h"}}, engine.ClickOutput{Target: runstatus.Target{Action: "show-run", Hook: "h", Review: true, Command: []string{"automations", "trust", "h", "--resume"}}}},
		{notifications.Notification{Source: notifications.SourceSystem, Title: "keys is failing", Target: runstatus.Target{Stream: "keys"}}, engine.ClickOutput{Target: runstatus.Target{Action: "show-stream", Stream: "keys", Command: []string{"streams", "show", "keys"}}}},
		{notifications.Notification{Source: notifications.SourceRun, Title: "PR", Target: runstatus.Target{URL: "https://github.com/o/r/pull/1"}}, engine.ClickOutput{Target: runstatus.Target{Action: "open-url", URL: "https://github.com/o/r/pull/1"}}},
		{notifications.Notification{Source: notifications.SourceSystem, Title: "Updated"}, engine.ClickOutput{Target: runstatus.Target{Action: "show-app"}}},
		{notifications.Notification{Source: notifications.SourceSystem, Title: "Updated to 2.0.0", Target: runstatus.Target{Action: "show-updates"}}, engine.ClickOutput{Target: runstatus.Target{Action: "show-updates"}}},
		{notifications.Notification{Source: notifications.SourceSystem, Title: "Finish setting up", Target: runstatus.Target{Action: "show-setup"}}, engine.ClickOutput{Target: runstatus.Target{Action: "show-setup"}}},
	} {
		n, want := c.n, c.want
		want.Notification = addNotification(t, a, n, now)
		if got := cliJSON[engine.ClickOutput](t, cfg, "notifications", "open", want.Notification); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, want %+v", n.Title, got, want)
		}
	}
	if len(opened) != 0 {
		t.Fatalf("a click opened %v", opened)
	}
	cliFails(t, cfg, "", "notifications", "open", "nope")
}

func TestNotificationsAck(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"r": "queue"}, nil)
	cfg := a.Layout.Config()
	now := time.Now()
	var ids []string
	for _, title := range []string{"Ana asked for the report", "Ben asked for a review"} {
		ids = append(ids, addNotification(t, a, notifications.Notification{Source: notifications.SourceRun, Title: title, Body: "b", Acknowledge: true, Target: runstatus.Target{Hook: "r"}}, now))
	}
	addNotification(t, a, notifications.Notification{Source: notifications.SourceSystem, Title: "r failed", Target: runstatus.Target{Hook: "r"}}, now.Add(-time.Hour))
	must(t, a.SyncStatus(now))
	if waiting := cliJSON[[]notifications.Notification](t, cfg, "notifications", "list", "--waiting"); len(waiting) != 2 {
		t.Fatalf("waiting: %+v", waiting)
	}
	if out, _ := cli(t, cfg, "status", "--json"); !strings.Contains(out, `"health": "attention"`) || !strings.Contains(out, `"pendingAcknowledgements": 2`) {
		t.Fatalf("status --json: %s", out)
	}
	for _, args := range [][]string{{"ack"}, {"ack", "--all", ids[0]}, {"list", "--source", "routine"}, {"list", "--limit", "-1"}, {"list", "--acknowledged", "--waiting"}} {
		cliFails(t, cfg, "", append([]string{"notifications"}, args...)...)
	}
	cliSays(t, cfg, "Acknowledged 1: Ana asked", "notifications", "ack", ids[0])
	if acked := cliJSON[AckOutput](t, cfg, "notifications", "ack", "--all"); len(acked.Acknowledged) != 1 || acked.Acknowledged[0].ID != ids[1] {
		t.Fatalf("ack --all: %+v", acked)
	}
	if out, _ := cli(t, cfg, "status"); strings.Contains(out, "Acknowledgement") {
		t.Fatalf("still waiting: %s", out)
	}
}

func TestNotificationClickAcknowledges(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"r": "queue"}, nil)
	cfg := a.Layout.Config()
	waiting := func() int { return ok(runstatus.Load(a.Layout.RunStatus()))(t).PendingAcknowledgements }
	plain := addNotification(t, a, notifications.Notification{Source: notifications.SourceRun, Title: "FYI", Target: runstatus.Target{Hook: "r", URL: "https://example.com/fyi"}}, time.Now())
	asked := addNotification(t, a, notifications.Notification{Source: notifications.SourceRun, Title: "Ana asked for a review", Body: "b",
		Acknowledge: true, Target: runstatus.Target{Hook: "r", URL: "https://github.com/o/r/pull/2"}}, time.Now())
	must(t, a.SyncStatus(time.Now()))
	if got := cliJSON[engine.ClickOutput](t, cfg, "notifications", "open", plain); got.Acknowledged || waiting() != 1 {
		t.Fatalf("a plain click: %+v, %d waiting", got, waiting())
	}
	if got := cliJSON[engine.ClickOutput](t, cfg, "notifications", "open", asked); !got.Acknowledged || waiting() != 0 {
		t.Fatalf("a waiting click: %+v, %d waiting", got, waiting())
	}
	n := ok(notifications.Get(a.Layout.Notifications(), asked))(t)
	if out := mustCLI(t, cfg, "notifications", "open", asked); strings.Contains(out, "acknowledged") || n.AcknowledgedAt == nil {
		t.Fatalf("clicked again: %s", out)
	}
	if again := ok(notifications.Get(a.Layout.Notifications(), asked))(t); !again.AcknowledgedAt.Equal(*n.AcknowledgedAt) {
		t.Fatalf("time moved: %v, was %v", again.AcknowledgedAt, n.AcknowledgedAt)
	}
}

func TestEachNotificationFilterListsWithItsFlags(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	now := time.Now()
	addNotification(t, a, notifications.Notification{Source: notifications.SourceRun, Title: "asks", Body: "b", Acknowledge: true}, now)
	addNotification(t, a, notifications.Notification{Source: notifications.SourceRun, Title: "says", Body: "b"}, now)
	addNotification(t, a, notifications.Notification{Source: notifications.SourceSystem, Title: "updated"}, now)
	want := map[string]string{"waiting": "asks", "run": "asks says", "system": "updated"}
	for _, s := range cliJSON[PathsOutput](t, cfg, "paths").Sections {
		for _, f := range s.Filters {
			args := []string{"notifications", "list"}
			if f.Waiting {
				args = append(args, "--waiting")
			}
			if f.Source != "" {
				args = append(args, "--source", f.Source)
			}
			titles := names(cliJSON[[]notifications.ListedNotification](t, cfg, args...), func(n notifications.ListedNotification) string { return n.Title })
			if got := strings.Join(titles, " "); got != want[f.Filter] {
				t.Errorf("%s lists %q, want %q", f.Filter, got, want[f.Filter])
			}
			delete(want, f.Filter)
		}
	}
	if len(want) != 0 {
		t.Errorf("no filter for %v", want)
	}
}

func names[T any](rows []T, name func(T) string) []string {
	out := []string{}
	for _, r := range rows {
		out = append(out, name(r))
	}
	return out
}

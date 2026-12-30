package cli

import (
	"context"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/cli/internal/browser"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func addNotification(t *testing.T, a *engine.CommandsOwn, n notifications.Notification, at time.Time) string {
	t.Helper()
	return enginetest.SaveNotification(t, a, n, at).ID
}

func TestNotificationClick(t *testing.T) {
	var opened []string
	swap(t, &browser.Open, func(target string) error { opened = append(opened, target); return nil })
	a := enginetest.Fixture(t, map[string]string{"r": "queue"}, nil)
	cfg := a.Layout.Config()
	now := time.Now()
	clicks := []struct {
		n    notifications.Notification
		want engine.ClickOutput
	}{
		{notifications.Notification{Source: notifications.SourceSystem, Title: "r failed", Target: runstatus.Target{Hook: "r", Run: "r/1"}}, engine.ClickOutput{Target: runstatus.Target{Action: "show-run", Hook: "r", Run: "r/1"}}},
		{notifications.Notification{Source: notifications.SourceSystem, Title: "h can't run", Target: runstatus.Target{Hook: "h"}}, engine.ClickOutput{Target: runstatus.Target{Action: "show-run", Hook: "h", Review: true}}},
		{notifications.Notification{Source: notifications.SourceSystem, Title: "keys is failing", Target: runstatus.Target{Stream: "keys"}}, engine.ClickOutput{Target: runstatus.Target{Action: "show-stream", Stream: "keys"}}},
		{notifications.Notification{Source: notifications.SourceRun, Title: "PR", Target: runstatus.Target{URL: "https://github.com/o/r/pull/1"}}, engine.ClickOutput{Target: runstatus.Target{Action: "open-url", URL: "https://github.com/o/r/pull/1"}}},
		{notifications.Notification{Source: notifications.SourceSystem, Title: "Updated"}, engine.ClickOutput{Target: runstatus.Target{Action: "show-app"}}},
		{notifications.Notification{Source: notifications.SourceSystem, Title: "Updated to 2.0.0", Target: runstatus.Target{Action: "show-updates"}}, engine.ClickOutput{Target: runstatus.Target{Action: "show-updates"}}},
		{notifications.Notification{Source: notifications.SourceSystem, Title: "Finish setting up", Target: runstatus.Target{Action: "show-setup"}}, engine.ClickOutput{Target: runstatus.Target{Action: "show-setup"}}},
	}
	for i, c := range clicks {
		clicks[i].want.Notification = addNotification(t, a, c.n, now)
	}
	enginetest.Daemon(t, cfg)
	for _, c := range clicks {
		if got := cliJSON[engine.ClickOutput](t, cfg, "notifications", "open", c.want.Notification); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", c.n.Title, got, c.want)
		}
	}
	if len(opened) != 0 {
		t.Fatalf("a click opened %v", opened)
	}
	cliFails(t, cfg, "", "notifications", "open", "nope")
}

func TestNotificationsAck(t *testing.T) {
	enginetest.UsePlanUsage(t)
	a := enginetest.Fixture(t, map[string]string{"r": "queue"}, nil)
	cfg := a.Layout.Config()
	now := time.Now()
	var ids []string
	for _, title := range []string{"Ana asked for the report", "Ben asked for a review"} {
		ids = append(ids, addNotification(t, a, notifications.Notification{Source: notifications.SourceRun, Title: title, Body: "b", Acknowledge: true, Target: runstatus.Target{Hook: "r"}}, now))
	}
	addNotification(t, a, notifications.Notification{Source: notifications.SourceSystem, Title: "r failed", Target: runstatus.Target{Hook: "r"}}, now.Add(-time.Hour))
	enginetest.Daemon(t, cfg)
	if waiting := cliJSON[[]notifications.Notification](t, cfg, "notifications", "list", "--waiting"); len(waiting) != 2 {
		t.Fatalf("waiting: %+v", waiting)
	}
	if out, _ := cli(t, cfg, "status", "--json"); !strings.Contains(out, `"health": "attention"`) || !strings.Contains(out, "2 notifications wait for me") {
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
	waiting := func() int {
		return len(ok(a.Notifications(notifications.Which{Whose: runstatus.Whose{Own: true}}))(t).Waiting())
	}
	plain := addNotification(t, a, notifications.Notification{Source: notifications.SourceRun, Title: "FYI", Target: runstatus.Target{Hook: "r", URL: "https://example.com/fyi"}}, time.Now())
	asked := addNotification(t, a, notifications.Notification{Source: notifications.SourceRun, Title: "Ana asked for a review", Body: "b",
		Acknowledge: true, Target: runstatus.Target{Hook: "r", URL: "https://github.com/o/r/pull/2"}}, time.Now())
	enginetest.Daemon(t, cfg)
	if got := cliJSON[engine.ClickOutput](t, cfg, "notifications", "open", plain); got.Acknowledged || waiting() != 1 {
		t.Fatalf("a plain click: %+v, %d waiting", got, waiting())
	}
	if got := cliJSON[engine.ClickOutput](t, cfg, "notifications", "open", asked); !got.Acknowledged || waiting() != 0 {
		t.Fatalf("a waiting click: %+v, %d waiting", got, waiting())
	}
	if out := mustCLI(t, cfg, "notifications", "open", asked); strings.Contains(out, "acknowledged") || !ok(ok(a.Notifications(notifications.Which{Whose: runstatus.Whose{Own: true}}))(t).Get(asked))(t).Acknowledged() {
		t.Fatalf("clicked again: %s", out)
	}
}

func TestEachNotificationFilterListsWithItsFlags(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"r": "queue"}, nil)
	cfg := a.Layout.Config()
	now := time.Now()
	addNotification(t, a, notifications.Notification{Source: notifications.SourceRun, Title: "asks", Body: "b", Acknowledge: true, Target: runstatus.Target{Hook: "r"}}, now)
	addNotification(t, a, notifications.Notification{Source: notifications.SourceRun, Title: "says", Body: "b"}, now)
	addNotification(t, a, notifications.Notification{Source: notifications.SourceSystem, Title: "updated"}, now)
	enginetest.Daemon(t, cfg)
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

type notifyingBackend struct{ calls []map[string]any }

func (notifyingBackend) Name() string { return "fake" }

func (b notifyingBackend) Run(ctx context.Context, j llm.Job) (*llm.Output, error) {
	var told []string
	for _, tool := range j.Tools {
		if tool.Name == engine.NotifyTool {
			for _, args := range b.calls {
				res, err := tool.Call(ctx, args)
				if err != nil {
					return nil, err
				}
				told = append(told, res.Content[0].(*sdk.TextContent).Text)
			}
		}
	}
	for _, tool := range j.Tools {
		if tool.Name == llm.OutcomeTool {
			_, _ = tool.Call(ctx, map[string]any{"outcome": "done", "reason": strings.Join(told, " | ")})
		}
	}
	return &llm.Output{Text: "ok"}, nil
}

func TestAPromptNotifiesMeWithTheAppsOwnTool(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	enginetest.UseBackend(t, notifyingBackend{calls: []map[string]any{
		{"title": "x", "url": "file:///etc/passwd"},
		{"title": "Ana asked for the report", "body": "in #team", "acknowledge": true},
	}})
	enginetest.Daemon(t, cfg)
	mustCLI(t, cfg, "routines", "create", "tell", "--source", "---\nautonomator.llmProviders: [claude-code]\nautonomator.outcome: {done: Told., nothingToDo: [], writes: [notify_me]}\ntools: [notify_me]\n---\nTell me. {{> memories}}\n")
	review := ok(cli(t, cfg, "routines", "trust", "tell", "--check"))(t)
	for _, want := range []string{"Notifications", "writes   notify_me\n"} {
		if !strings.Contains(review, want) {
			t.Errorf("the review lacks %q:\n%s", want, review)
		}
	}
	mustCLI(t, cfg, "routines", "trust", "tell", "--yes")
	if _, err := a.RunByDaemon(context.Background(), engine.RunAsked{Name: "tell", DryRun: true}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if f, err := a.Notifications(notifications.Which{Whose: runstatus.Whose{Own: true}}); err != nil || len(f.Notifications) != 0 {
		t.Fatalf("a dry run notified: %+v %v", f, err)
	}
	res, err := a.RunByDaemon(context.Background(), engine.RunAsked{Name: "tell"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Agent.Reason, "http or https URL with a host: file:///etc/passwd | Shown; it waits for me to acknowledge it.") {
		t.Errorf("what the model was told: %s", res.Agent.Reason)
	}
	f, err := a.Notifications(notifications.Which{Whose: runstatus.Whose{Own: true}})
	if err != nil || len(f.Notifications) != 1 {
		t.Fatalf("%+v %v", f, err)
	}
	if n := f.Notifications[0]; n.Title != "Ana asked for the report" || !n.Waiting || n.Source != notifications.SourceRun || n.Hook != "tell" || n.Run != res.ID {
		t.Errorf("the notification: %+v", n)
	}
}

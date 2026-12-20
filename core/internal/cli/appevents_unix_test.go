//go:build unix

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func TestAHookHearsTheAppsEvents(t *testing.T) {
	enginetest.UsePlanUsage(t)
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	enginetest.Daemon(t, cfg)
	enginetest.AddProgram(t, a, "asker", "executable: ./prog\nwrites: false\n", `echo '{"title":"after","body":"b","acknowledge":true}' >> "$PA_NOTIFY"`+"\n", true)
	heard := filepath.Join(t.TempDir(), "heard")
	hook := routineFiles(t, "routine.yaml", "executable: ./act\nwrites: false\non: {stream: app-events}\n", "act", "cat >> '"+heard+"'\necho >> '"+heard+"'\n")
	addNotification(t, a, notifications.Notification{Source: notifications.SourceSystem, Title: "before"}, time.Now())
	cliSays(t, cfg, "It runs when any event (from app-events)", "hooks", "add", "on-app", "--from", hook)
	if v := cliJSON[views.HookView](t, cfg, "hooks", "trust", "on-app", "--check"); len(v.Dependencies) != 0 {
		t.Fatalf("a built-in stream to trust: %+v", v.Dependencies)
	}
	cliSays(t, cfg, "Turned on-app on", "hooks", "trust", "on-app", "--yes", "--resume")
	if streams := cliJSON[[]views.StreamView](t, cfg, "streams", "list"); len(streams) != 0 {
		t.Fatalf("streams list: %+v", streams)
	}
	gathered := func() string {
		st, err := a.Status(t.Context(), engine.StatusQuery{Detail: runstatus.DetailAll})
		if err == nil && slices.ContainsFunc(st.Nodes, func(n runstatus.Node) bool { return !n.Held }) {
			return "gathered"
		}
		return "gathering"
	}
	if got := waitFor(t, gathered, "gathered"); got != "gathered" {
		t.Fatal("the daemon's first gathering never ended")
	}
	mustCLI(t, cfg, "run", "asker")
	got := waitFor(t, func() string {
		b, _ := os.ReadFile(heard)
		if strings.Contains(string(b), `"title":"after"`) && strings.Contains(string(b), `"type":"status"`) {
			return "both"
		}
		return string(b)
	}, "both")
	if b, _ := os.ReadFile(heard); got != "both" || strings.Contains(string(b), `"title":"before"`) {
		t.Fatalf("heard %s", b)
	}
}

func TestAHookOnTheAppEventsTemplateHearsTheBuiltInStreamAfterAnUpgrade(t *testing.T) {
	enginetest.UsePlanUsage(t)
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	stop := enginetest.Daemon(t, cfg)
	heard := filepath.Join(t.TempDir(), "heard")
	hook := routineFiles(t, "routine.yaml", "executable: ./act\nwrites: false\non: {stream: app-events, type: notification}\n", "act", "cat >> '"+heard+"'\necho >> '"+heard+"'\n")
	shipped := routineFiles(t, streams.File, "description: The app's notifications and health changes\nexecutable: ./events\nmode: live\nevents:\n"+
		"  notification: the app notifies\n  status: the app's health changes\n", "events", "exec \"$PA_APP\" --config \"$PA_CONFIG\" events\n")
	mustCLI(t, cfg, "streams", "add", "app-events", "--from", shipped)
	mustCLI(t, cfg, "hooks", "add", "on-app", "--from", hook)
	mustCLI(t, cfg, "hooks", "trust", "on-app", "--yes")
	cursor := time.Now().Add(-time.Minute)
	stop()
	seen := addNotification(t, a, notifications.Notification{Source: notifications.SourceSystem, Title: "seen"}, cursor.Add(-10*time.Minute))
	unseen := addNotification(t, a, notifications.Notification{Source: notifications.SourceSystem, Title: "unseen"}, cursor.Add(-5*time.Minute))

	_ = ok(settings.Store{Path: cfg, Extra: settings.FieldSettings("hooks.on-app.", nil, settings.EnabledFields)}.Set("hooks.on-app.enabled", "true"))(t)
	state := map[string]any{"version": 1, "streams": map[string]any{"app-events": map[string]any{"cursor": cursor.Format(time.RFC3339Nano), "seen": map[string]any{seen: time.Now()},
		"error": "unknown command \"events\"", "errorAt": time.Now()}}}
	must(t, os.WriteFile(a.Layout.StreamState(), ok(json.Marshal(state))(t), 0o600))
	must(t, os.Remove(a.Layout.Migrated()))
	enginetest.Daemon(t, cfg)

	got := waitFor(t, func() string {
		if b, _ := os.ReadFile(heard); !strings.Contains(string(b), unseen) {
			return string(b)
		}
		return "heard"
	}, "heard")
	if b, _ := os.ReadFile(heard); got != "heard" || strings.Contains(string(b), seen) {
		t.Fatalf("heard %s", b)
	}
	if streams := cliJSON[[]views.StreamView](t, cfg, "streams", "list"); len(streams) != 0 {
		t.Fatalf("the template is still installed: %+v", streams)
	}
}

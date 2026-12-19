//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/store"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
)

func TestAHookHearsTheAppsEvents(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	enginetest.UsePlanUsage()
	enginetest.Daemon(t, cfg)
	heard := filepath.Join(t.TempDir(), "heard")
	hook := routineFiles(t, "routine.yaml", "executable: ./act\nwrites: false\non: {stream: app-events}\n", "act", "cat >> '"+heard+"'\necho >> '"+heard+"'\n")
	stream := routineFiles(t, store.StreamFile, "executable: ./watch\nmode: live\n", "watch", "true\n")
	cliFails(t, cfg, "app-events is a stream built into the app", "streams", "add", "app-events", "--from", stream)
	addNotification(t, a, notifications.Notification{Source: notifications.SourceSystem, Title: "before"}, time.Now())
	cliSays(t, cfg, "It runs when any event (from app-events)", "hooks", "add", "on-app", "--from", hook)
	if v := cliJSON[views.HookView](t, cfg, "hooks", "trust", "on-app", "--check"); len(v.Dependencies) != 0 {
		t.Fatalf("a built-in stream to trust: %+v", v.Dependencies)
	}
	cliSays(t, cfg, "Turned on-app on", "hooks", "trust", "on-app", "--yes", "--resume")
	if streams := cliJSON[[]views.StreamView](t, cfg, "streams", "list"); len(streams) != 0 {
		t.Fatalf("streams list: %+v", streams)
	}
	addNotification(t, a, notifications.Notification{Source: notifications.SourceRun, Title: "after", Acknowledge: true}, time.Now())
	must(t, a.Changed())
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

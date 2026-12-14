package engine

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

func TestRunNotification(t *testing.T) {
	files := LayoutOf(filepath.Join(t.TempDir(), "config.yaml"))
	h := &host{a: &App{Layout: files}, run: plugins.Run{Run: pluginapi.Run{Hook: "scout", ID: "scout/2026-11-23T090000"}}}
	for _, bad := range []pluginapi.Notice{{Title: " "}, {Title: "x", Acknowledge: true}, {Title: "x", URL: "file:///etc/passwd"}, {Title: "x", URL: "https://"}} {
		if _, err := h.Notify(bad); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	id, err := h.Notify(pluginapi.Notice{Title: "Ana asked for the report", Body: "in #team", Urgent: true, Acknowledge: true})
	if err != nil {
		t.Fatal(err)
	}
	n, err := notifications.Get(files.Notifications(), id)
	if err != nil || n.Source != notifications.SourceRun || !n.Waiting() || !n.Urgent ||
		n.Hook != "scout" || n.Run != "scout/2026-11-23T090000" || n.Body != "in #team" {
		t.Fatalf("%+v %v", n, err)
	}
	s, _ := runstatus.Load(files.RunStatus())
	if s.Health != runstatus.HealthAttention || len(s.Waiting) != 1 || s.Waiting[0].ID != id {
		t.Fatalf("status: %+v", s)
	}
	for range NotifyLimit - 1 {
		if _, err := h.Notify(pluginapi.Notice{Title: "more"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.Notify(pluginapi.Notice{Title: "one too many"}); err == nil {
		t.Fatal("a run notified past its limit")
	}
}

func TestANotificationOfARunOnEventsSaysItsRoutine(t *testing.T) {
	a := testApp(t)
	path := filepath.Join(t.TempDir(), "scout.prompt")
	if err := os.WriteFile(path, []byte("---\nautonomator.on: {stream: cal}\nautonomator.outcome: {done: Scouted, nothingToDo: []}\n---\nScout.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := storeAdd(a, "scout", path, false); err != nil {
		t.Fatal(err)
	}
	h := &host{a: a, run: plugins.Run{Run: pluginapi.Run{Hook: "scout", ID: "scout/2026-11-23T090000"}}}
	id, err := h.Notify(pluginapi.Notice{Title: "Ana joined"})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := notifications.Get(a.Layout.Notifications(), id); err != nil || n.Hook != "scout" {
		t.Fatalf("%+v %v", n, err)
	}
}

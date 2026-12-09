package engine

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

// A plugin's notice is the app's notification about the run: refused
// without a title, a body to acknowledge, or with a link that isn't http(s);
// one to acknowledge is in run status (so health is attention) until it's
// acknowledged.
func TestRunNotification(t *testing.T) {
	files := LayoutOf(filepath.Join(t.TempDir(), "config.yaml"))
	a := &App{Layout: files}
	h := &host{a: &App{Layout: files}, run: plugins.Run{Run: pluginapi.Run{Routine: "scout", ID: "scout/2026-11-23T090000"}}}
	for _, bad := range []pluginapi.Notice{{Title: " "}, {Title: "x", Acknowledge: true}, {Title: "x", URL: "file:///etc/passwd"}, {Title: "x", URL: "https://"}} {
		if _, err := h.Notify(bad); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	linked, err := h.Notify(pluginapi.Notice{Title: "PR reviewed", URL: "https://github.com/o/r/pull/1"})
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := notifications.Get(files.Notifications(), linked); n.URL != "https://github.com/o/r/pull/1" || n.Waiting() || n.Kind != notifications.KindRun {
		t.Fatalf("linked: %+v", n)
	}
	if s, _ := runstatus.Load(files.RunStatus()); s.Health == runstatus.HealthError || s.Health == runstatus.HealthAttention {
		t.Fatalf("a link alone counted: %s", s.Health)
	}
	id, err := h.Notify(pluginapi.Notice{Title: "Ana asked for the report", Body: "in #team", Urgent: true, Acknowledge: true})
	if err != nil {
		t.Fatal(err)
	}
	n, err := notifications.Get(files.Notifications(), id)
	if err != nil || n.Kind != notifications.KindRun || !n.Waiting() || !n.Urgent ||
		n.Routine != "scout" || n.Run != "scout/2026-11-23T090000" || n.Hook || n.Body != "in #team" {
		t.Fatalf("%+v %v", n, err)
	}
	s, _ := runstatus.Load(files.RunStatus())
	if s.Health != runstatus.HealthAttention || len(s.Waiting) != 1 || s.Waiting[0].ID != id {
		t.Fatalf("status: %+v", s)
	}
	if _, err := a.Acknowledge(nil, false, time.Now()); err == nil {
		t.Fatal("acknowledged nothing named")
	}
	if done, err := a.Acknowledge([]string{id}, false, time.Now()); err != nil || len(done) != 1 {
		t.Fatal(done, err)
	}
	if s, _ := runstatus.Load(files.RunStatus()); s.Health != runstatus.HealthNone || len(s.Waiting) != 0 {
		t.Fatalf("still waiting: %+v", s)
	}
}

// Open (a click) acknowledges one that waits, so health drops from
// attention; one that doesn't wait, or was acknowledged already, is left
// as it is.
func TestOpenAcknowledges(t *testing.T) {
	files := LayoutOf(filepath.Join(t.TempDir(), "config.yaml"))
	a := &App{Layout: files}
	h := &host{a: &App{Layout: files}, run: plugins.Run{Run: pluginapi.Run{Routine: "scout", ID: "scout/2026-11-23T090000"}}}
	plain, err := h.Notify(pluginapi.Notice{Title: "FYI"})
	if err != nil {
		t.Fatal(err)
	}
	asked, err := h.Notify(pluginapi.Notice{Title: "Ana asked for the report", Body: "in #team", Acknowledge: true})
	if err != nil {
		t.Fatal(err)
	}
	health := func() runstatus.Health {
		t.Helper()
		s, err := runstatus.Load(files.RunStatus())
		if err != nil {
			t.Fatal(err)
		}
		return s.Health
	}
	if h := health(); h != runstatus.HealthAttention {
		t.Fatalf("before: %s", h)
	}
	t0 := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	if n, acked, err := a.Open(plain, t0); err != nil || acked || n.ID != plain || n.AcknowledgedAt != nil {
		t.Fatalf("plain: %+v %v %v", n, acked, err)
	}
	if h := health(); h != runstatus.HealthAttention {
		t.Fatalf("after a plain one: %s", h)
	}
	if n, acked, err := a.Open(asked, t0); err != nil || !acked || n.ID != asked || n.AcknowledgedAt == nil || !n.AcknowledgedAt.Equal(t0) {
		t.Fatalf("waiting: %+v %v %v", n, acked, err)
	}
	if h := health(); h != runstatus.HealthNone {
		t.Fatalf("after: %s", h)
	}
	if n, acked, err := a.Open(asked, t0.Add(time.Hour)); err != nil || acked || !n.AcknowledgedAt.Equal(t0) {
		t.Fatalf("again: %+v %v %v", n, acked, err)
	}
	if _, _, err := a.Open("nope", t0); err == nil {
		t.Fatal("opened an unknown one")
	}
}

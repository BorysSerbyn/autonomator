package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/store"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

func TestRunNotification(t *testing.T) {
	a := testApp(t)
	h := &host{a: a, run: plugins.Run{Run: pluginapi.Run{Hook: "scout", ID: "scout/2026-11-23T090000"}}}
	for _, bad := range []pluginapi.Notice{{Title: " "}, {Title: "x", Acknowledge: true}, {Title: "x", URL: "file:///etc/passwd"}, {Title: "x", URL: "https://"}} {
		if _, err := h.Notify(bad); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	id, err := h.Notify(pluginapi.Notice{Title: "Ana asked for the report", Body: "in #team", Urgent: true, Acknowledge: true})
	if err != nil {
		t.Fatal(err)
	}
	n, err := ok(a.notesOf("", false))(t).Get(id)
	if err != nil || n.Source != notifications.SourceRun || !n.Waiting() || !n.Urgent ||
		n.Hook != "scout" || n.Run != "scout/2026-11-23T090000" || n.Body != "in #team" {
		t.Fatalf("%+v %v", n, err)
	}
	s := judgedStatus(t, a, time.Now())
	if s.PendingAcknowledgements != 1 || len(s.Reasons) != 1 || s.Reasons[0].Text != "1 notification waits for me to acknowledge it" {
		t.Fatalf("status: %+v", s)
	}
	for range notifications.MaxPerRun - 1 {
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
	if n, err := ok(a.Notifications())(t).Get(id); err != nil || n.Hook != "scout" {
		t.Fatalf("%+v %v", n, err)
	}
}

func TestAnAutomationAsksOnlySoManyWaitingNotifications(t *testing.T) {
	a := testApp(t)
	x := writePrompt(t, a, "scout", "autonomator.schedule: \"0 9 * * *\"\n")
	if err := a.SetEnabled(x, true); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for i := range notifications.MaxWaiting + 1 {
		h := &host{a: a, run: plugins.Run{Run: pluginapi.Run{Hook: "scout", ID: fmt.Sprintf("scout/2026-11-23T09000%d", i)}}}
		id, err := h.Notify(pluginapi.Notice{Title: "Reply to Ana", Body: "in #team", Acknowledge: true})
		if (err != nil) != (i == notifications.MaxWaiting) {
			t.Fatalf("ask %d: %v", i, err)
		}
		ids = append(ids, id)
	}
	if e := entryOf(t, a, "scout"); !strings.Contains(e.Summary, "can't ask for more") {
		t.Fatalf("no problem: %+v", e)
	}
	if _, err := a.Acknowledge(ids[:1], false, time.Now()); err != nil {
		t.Fatal(err)
	}
	if e := entryOf(t, a, "scout"); strings.Contains(e.Summary, "can't ask for more") {
		t.Fatalf("still: %+v", e)
	}
}
func TestANotificationIsAcknowledgedByOneClickOnly(t *testing.T) {
	a := testApp(t)
	for range 20 {
		n, err := a.Notify(notifications.Notification{Source: notifications.SourceRun, Title: "Ana asked", Body: "in #team", Acknowledge: true}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		var acknowledged atomic.Int32
		var clicks sync.WaitGroup
		for range 8 {
			clicks.Go(func() {
				if c, err := a.Click(n.ID, time.Now()); err == nil && c.Acknowledged {
					acknowledged.Add(1)
				}
			})
		}
		clicks.Wait()
		if got := acknowledged.Load(); got != 1 {
			t.Fatalf("%d clicks at once (a notification and its row, two desktops) each said they acknowledged it", got)
		}
	}
}

func TestNotificationsWaitingOnSeveralThingsAreAcknowledgedTogether(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "sheet", "autonomator.schedule: \"0 9 * * *\"\n")
	if err := a.graph.reload(); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, hook := range []string{"sheet", "gone"} {
		n, err := a.Notify(notifications.Notification{Source: notifications.SourceRun, Title: "asks", Acknowledge: true, Target: runstatus.Target{Hook: hook}}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, n.ID)
	}
	if s := judgedStatus(t, a, time.Now()); s.PendingAcknowledgements != 2 {
		t.Fatalf("waiting: %d", s.PendingAcknowledgements)
	}
	if done, err := a.Acknowledge(ids, false, time.Now()); err != nil || len(done) != 2 {
		t.Fatalf("acknowledged %+v, %v", done, err)
	}
	if s := judgedStatus(t, a, time.Now()); s.PendingAcknowledgements != 0 || len(ok(a.Notifications())(t).Waiting()) != 0 || len(ok(a.Notifications())(t).Notifications) != 2 {
		t.Fatalf("still waiting: %d", s.PendingAcknowledgements)
	}
}

func TestTheInboxKeepsEveryRecentNotificationAndWhatWaits(t *testing.T) {
	a := testApp(t)
	now := time.Now()
	old := now.Add(-31 * 24 * time.Hour)
	said := func(title string, waits bool, at time.Time) {
		t.Helper()
		if _, err := a.addRunNotification("scout", "routines", "scout/"+title, pluginapi.Notice{Title: title, Body: "b", Acknowledge: waits}, func() time.Time { return at }); err != nil {
			t.Fatal(err)
		}
	}
	said("waits", true, old)
	said("old", false, old)
	for i := range 250 {
		said(fmt.Sprint(i), false, now)
	}
	b := a.reloaded(t)
	ms, err := pruneHistory(context.Background(), b, dispatch.Due{})
	if err != nil || b.graph.loop.apply(ms...) != nil {
		t.Fatal(err)
	}
	list, err := b.ListNotifications([]string{""}, notifications.Filter{}, 0)
	if err != nil || len(list) != 251 || list[0].Title != "waits" || slices.ContainsFunc(list, func(n notifications.ListedNotification) bool { return n.Title == "old" }) {
		t.Fatalf("%d kept, %v", len(list), err)
	}
}

func TestDeletingARoutineDropsWhatItAskedToBeAcknowledged(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "scout", "autonomator.schedule: \"0 9 * * *\"\n")
	writePrompt(t, a, "standup", "autonomator.schedule: \"0 9 * * *\"\n")
	a.LoadInstallations()
	for _, hook := range []string{"scout", "standup"} {
		if _, err := a.addRunNotification(hook, "routines", hook+"/1", pluginapi.Notice{Title: hook, Body: "b", Acknowledge: true}, time.Now); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.Delete(store.Writers(), Hooks, "scout"); err != nil {
		t.Fatal(err)
	}
	if list, err := a.ListNotifications([]string{""}, notifications.Filter{Waiting: true}, 0); err != nil || len(list) != 1 || list[0].Title != "standup" {
		t.Fatalf("%+v %v", list, err)
	}
}

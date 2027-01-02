package engine

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func notifyAt(a *App, n notifications.Notification, at time.Time) (notifications.Notification, error) {
	c := &notified{Notification: notifications.New(n, at)}
	return c.Notification, a.graph.appliesAndSettles(context.Background(), c)
}

func runNotice(hook, run, title string, waits bool) notifications.Notification {
	return notifications.Notification{Source: notifications.SourceRun, Title: title, Body: "b", Acknowledge: waits,
		Target: runstatus.Target{Hook: hook, Section: "routines", Run: run}}
}

func TestAnAutomationAsksOnlySoManyWaitingNotifications(t *testing.T) {
	a := testApp(t)
	x := writePrompt(t, a, "scout", "autonomator.schedule: \"0 9 * * *\"\n")
	if _, err := asked(a).SetEnabled(x.Store(), x.Name(), true); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for i := range notifications.MaxWaiting + 1 {
		n, err := notifyAt(a, runNotice("scout", fmt.Sprintf("scout/2026-11-23T09000%d", i), "Reply to Ana", true), time.Now())
		if (err != nil) != (i == notifications.MaxWaiting) {
			t.Fatalf("ask %d: %v", i, err)
		}
		ids = append(ids, n.ID)
	}
	if e := entryOf(t, a, "scout"); problemSaying(e.Problems, "can't ask for more") == nil {
		t.Fatalf("no problem: %+v", e)
	}
	if _, err := asked(a).Acknowledge(ids[:1], false); err != nil {
		t.Fatal(err)
	}
	if e := entryOf(t, a, "scout"); problemSaying(e.Problems, "can't ask for more") != nil {
		t.Fatalf("still: %+v", e)
	}
}
func TestANotificationIsAcknowledgedByOneClickOnly(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "triage", "autonomator.schedule: \"0 9 * * *\"\n")
	for range 20 {
		n, err := notifyAt(a, notifications.Notification{Source: notifications.SourceRun, Title: "Ana asked", Body: "in #team", Acknowledge: true, Target: runstatus.Target{Hook: "triage"}}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		var acknowledged atomic.Int32
		var clicks sync.WaitGroup
		for range 8 {
			clicks.Go(func() {
				if c, err := asked(a).Click(n.ID); err == nil && c.Acknowledged {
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
	writePrompt(t, a, "triage", "autonomator.schedule: \"0 9 * * *\"\n")
	if err := a.graph.settle(t.Context()); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, hook := range []string{"sheet", "triage"} {
		n, err := notifyAt(a, notifications.Notification{Source: notifications.SourceRun, Title: "asks", Acknowledge: true, Target: runstatus.Target{Hook: hook}}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, n.ID)
	}
	if s := judgedStatus(t, a, time.Now()); waiting(s) != 2 {
		t.Fatalf("waiting: %d", waiting(s))
	}
	if done, err := asked(a).Acknowledge(ids, false); err != nil || len(done) != 2 {
		t.Fatalf("acknowledged %+v, %v", done, err)
	}
	if s := judgedStatus(t, a, time.Now()); waiting(s) != 0 || len(ok(asked(a).Notifications(notifications.Which{Whose: runstatus.Whose{Own: true}}))(t).Waiting()) != 0 || len(ok(asked(a).Notifications(notifications.Which{Whose: runstatus.Whose{Own: true}}))(t).Notifications) != 2 {
		t.Fatalf("still waiting: %d", waiting(s))
	}
}

func TestTheToolKeepsEveryRecentNotificationAndWhatWaits(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "scout", "autonomator.schedule: \"0 9 * * *\"\n")
	now := time.Now()
	old := now.Add(-31 * 24 * time.Hour)
	said := func(title string, waits bool, at time.Time) {
		t.Helper()
		if _, err := notifyAt(a, runNotice("scout", "scout/"+title, title, waits), at); err != nil {
			t.Fatal(err)
		}
	}
	said("waits", true, old)
	said("old", false, old)
	for i := range 250 {
		said(fmt.Sprint(i), false, now)
	}
	b := a.reloaded(t)
	if err := ranNamed(b, "prune the notifications"); err != nil {
		t.Fatal(err)
	}
	list, err := asked(b).ListNotifications(runstatus.Whose{Own: true}, notifications.Filter{}, 0)
	if err != nil || len(list) != 251 || list[0].Title != "waits" || slices.ContainsFunc(list, func(n notifications.ListedNotification) bool { return n.Title == "old" }) {
		t.Fatalf("%d kept, %v", len(list), err)
	}
}

func TestDeletingARoutineDropsWhatWaitedOnIt(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "scout", "autonomator.schedule: \"0 9 * * *\"\n")
	writePrompt(t, a, "standup", "autonomator.schedule: \"0 9 * * *\"\n")
	a.LoadInstallations()
	for _, hook := range []string{"scout", "standup"} {
		if _, err := notifyAt(a, runNotice(hook, hook+"/1", hook, true), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := asked(a).Delete(Hooks, "scout"); err != nil {
		t.Fatal(err)
	}
	if list, err := asked(a).ListNotifications(runstatus.Whose{Own: true}, notifications.Filter{Waiting: true}, 0); err != nil || len(list) != 1 || list[0].Title != "standup" {
		t.Fatalf("%+v %v", list, err)
	}
	if list, err := asked(a).ListNotifications(runstatus.Whose{Own: true}, notifications.Filter{Acknowledged: true}, 0); err != nil || len(list) != 0 {
		t.Fatalf("what waited on a routine deleted reads as acknowledged: %+v %v", list, err)
	}
	if all, err := asked(a).ListNotifications(runstatus.Whose{Own: true}, notifications.Filter{}, 0); err != nil || len(all) != 1 {
		t.Fatalf("what waited on a routine deleted is still kept: %+v %v", all, err)
	}
}

func TestWhatWaitsIsShownWhilePaused(t *testing.T) {
	a := testApp(t)
	paused := writePrompt(t, a, "scout", "autonomator.schedule: \"0 9 * * *\"\n")
	x := writePrompt(t, a, "standup", "autonomator.schedule: \"0 9 * * *\"\n")
	if _, err := asked(a).SetEnabled(x.Store(), x.Name(), true); err != nil {
		t.Fatal(err)
	}
	if _, err := asked(a).SetEnabled(paused.Store(), paused.Name(), false); err != nil {
		t.Fatal(err)
	}
	why := said.T("too many runs")
	sets(a.graph, func(w looper.Write) { a.graph.automation("standup").paused.Store(w, &pause{PastRate: &why}) })
	for _, hook := range []string{"scout", "standup"} {
		if _, err := notifyAt(a, runNotice(hook, hook+"/1", hook, true), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	s := judgedStatus(t, a, time.Now())
	for _, hook := range []string{"scout", "standup"} {
		if problemSaying(s.Reaching(), hook+": 1 notification waits for me to acknowledge it") == nil || waiting(s) != 2 {
			t.Fatalf("%s's paused: %d wait, %+v", hook, waiting(s), s.Reaching())
		}
	}
}

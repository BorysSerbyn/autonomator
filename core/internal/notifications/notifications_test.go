package notifications

import (
	"slices"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func add(t *testing.T, f *File, n Notification, at time.Time, keep Keep) Notification {
	t.Helper()
	n = New(n, at)
	if err := f.Add(n, keep, 0); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestAddDeliverPrune(t *testing.T) {
	f := &File{}
	now := time.Date(2026, 11, 19, 9, 0, 0, 0, time.UTC)
	old := add(t, f, Notification{Source: SourceSystem, Title: "old"}, now.Add(-40*24*time.Hour), DefaultKeep)
	a := add(t, f, Notification{Source: SourceSystem, Title: "a"}, now, DefaultKeep)
	if len(f.Notifications) != 1 || f.Notifications[0].ID != a.ID {
		t.Fatalf("old ones pruned past 30 days: %+v", f.Notifications)
	}
	if _, err := f.Get(old.ID); err == nil {
		t.Fatal("pruned notification still found")
	}
	f.MarkDelivered([]string{a.ID}, now)
	if n, _ := f.Get(a.ID); n.DeliveredAt == nil {
		t.Fatal("not marked delivered")
	}
}

func TestList(t *testing.T) {
	f := &File{}
	now := time.Date(2026, 11, 19, 9, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return now.Add(time.Duration(m) * time.Minute) }
	failed := add(t, f, Notification{Source: SourceSystem, Title: "r failed"}, at(0), DefaultKeep)
	oldWait := add(t, f, Notification{Source: SourceRun, Title: "old ask", Body: "b", Acknowledge: true}, at(1), DefaultKeep)
	update := add(t, f, Notification{Source: SourceSystem, Title: "Updated"}, at(2), DefaultKeep)
	acked := add(t, f, Notification{Source: SourceRun, Title: "acked", Body: "b", Acknowledge: true}, at(3), DefaultKeep)
	newWait := add(t, f, Notification{Source: SourceRun, Title: "new ask", Body: "b", Acknowledge: true}, at(4), DefaultKeep)
	link := add(t, f, Notification{Source: SourceRun, Title: "PR", Target: runstatus.Target{URL: "https://x.test/1"}}, at(5), DefaultKeep)
	if _, err := f.Acknowledge([]string{acked.ID}, false, at(6)); err != nil {
		t.Fatal(err)
	}
	f.MarkDelivered([]string{failed.ID, link.ID}, at(6))
	ids := func(list []ListedNotification) []string {
		out := []string{}
		for _, n := range list {
			out = append(out, n.ID)
		}
		return out
	}
	check := func(name string, got []ListedNotification, want ...Notification) {
		t.Helper()
		w := []string{}
		for _, n := range want {
			w = append(w, n.ID)
		}
		if !slices.Equal(ids(got), w) {
			t.Errorf("%s: %v, want %v", name, ids(got), w)
		}
	}
	all := f.List(Filter{}, 0)
	check("all", all, newWait, oldWait, link, acked, update, failed)
	if !all[0].Waiting || all[2].Waiting || all[3].Waiting || all[0].Source != SourceRun || all[5].Source != SourceSystem {
		t.Errorf("fields: %+v", all)
	}
	check("waiting", f.List(Filter{Waiting: true}, 0), newWait, oldWait)
	check("system", f.List(Filter{Source: SourceSystem}, 0), update, failed)
	check("pending", f.List(Filter{Pending: true}, 0), oldWait, update, acked, newWait)
	check("limit", f.List(Filter{}, 3), newWait, oldWait, link)
}

func TestKeep(t *testing.T) {
	f := &File{}
	now := time.Date(2026, 11, 19, 9, 0, 0, 0, time.UTC)
	keep := Keep{Count: 3, For: 2 * 24 * time.Hour}
	wait := add(t, f, Notification{Source: SourceRun, Title: "ask", Body: "b", Acknowledge: true}, now.Add(-10*24*time.Hour), keep)
	for i := 4; i >= 0; i-- {
		add(t, f, Notification{Source: SourceSystem, Title: "n"}, now.Add(time.Duration(i)*time.Minute), keep)
	}
	if len(f.Notifications) != 4 || f.Notifications[0].ID != wait.ID || f.Notifications[1].At != now.Add(2*time.Minute) {
		t.Fatalf("kept, in time order: %+v", f.Notifications)
	}
	f.Prune(Keep{Count: 1, For: keep.For}, now.Add(time.Hour))
	if len(f.Notifications) != 2 || f.Notifications[1].At != now.Add(4*time.Minute) {
		t.Fatalf("pruned to 1: %+v", f.Notifications)
	}
	f.Prune(keep, now.Add(3*24*time.Hour))
	if len(f.Notifications) != 1 || f.Notifications[0].ID != wait.ID {
		t.Fatalf("pruned past For: %+v", f.Notifications)
	}
}

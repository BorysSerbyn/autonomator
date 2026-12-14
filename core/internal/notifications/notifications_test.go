package notifications

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestAddDeliverPrune(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notifications.json")
	now := time.Date(2026, 11, 19, 9, 0, 0, 0, time.UTC)
	old, _ := Add(path, Notification{Source: SourceSystem, Title: "old"}, clock(now.Add(-40*24*time.Hour)), DefaultKeep)
	a, err := Add(path, Notification{Source: SourceSystem, Title: "a"}, clock(now), DefaultKeep)
	if err != nil || a.ID == "" {
		t.Fatal(a, err)
	}
	f, _ := Load(path)
	if len(f.Notifications) != 1 || f.Notifications[0].ID != a.ID {
		t.Fatalf("old ones pruned past 30 days: %+v", f.Notifications)
	}
	if _, err := Get(path, old.ID); err == nil {
		t.Fatal("pruned notification still found")
	}
	if err := MarkDelivered(path, []string{a.ID}, now); err != nil {
		t.Fatal(err)
	}
	if n, _ := Get(path, a.ID); n.DeliveredAt == nil {
		t.Fatal("not marked delivered")
	}
}

func TestList(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notifications.json")
	now := time.Date(2026, 11, 19, 9, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return now.Add(time.Duration(m) * time.Minute) }
	failed, _ := Add(path, Notification{Source: SourceSystem, Title: "r failed"}, clock(at(0)), DefaultKeep)
	oldWait, _ := Add(path, Notification{Source: SourceRun, Title: "old ask", Body: "b", Acknowledge: true}, clock(at(1)), DefaultKeep)
	update, _ := Add(path, Notification{Source: SourceSystem, Title: "Updated"}, clock(at(2)), DefaultKeep)
	acked, _ := Add(path, Notification{Source: SourceRun, Title: "acked", Body: "b", Acknowledge: true}, clock(at(3)), DefaultKeep)
	newWait, _ := Add(path, Notification{Source: SourceRun, Title: "new ask", Body: "b", Acknowledge: true}, clock(at(4)), DefaultKeep)
	link, _ := Add(path, Notification{Source: SourceRun, Title: "PR", Target: runstatus.Target{URL: "https://x.test/1"}}, clock(at(5)), DefaultKeep)
	if _, err := Acknowledge(path, []string{acked.ID}, false, at(6)); err != nil {
		t.Fatal(err)
	}
	if err := MarkDelivered(path, []string{failed.ID, link.ID}, at(6)); err != nil {
		t.Fatal(err)
	}
	f, _ := Load(path)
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
	check("before", f.List(Filter{Before: link.ID}, 2), acked, update)
	check("before, filtered", f.List(Filter{Before: oldWait.ID, Source: SourceSystem}, 0), update, failed)
}

func TestKeep(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notifications.json")
	now := time.Date(2026, 11, 19, 9, 0, 0, 0, time.UTC)
	keep := Keep{Count: 3, For: 2 * 24 * time.Hour}
	wait, _ := Add(path, Notification{Source: SourceRun, Title: "ask", Body: "b", Acknowledge: true}, clock(now.Add(-10*24*time.Hour)), keep)
	for i := range 5 {
		_, _ = Add(path, Notification{Source: SourceSystem, Title: "n"}, clock(now.Add(time.Duration(i)*time.Minute)), keep)
	}
	f, _ := Load(path)
	if len(f.Notifications) != 4 || f.Notifications[0].ID != wait.ID || f.Notifications[1].At != now.Add(2*time.Minute) {
		t.Fatalf("kept %+v", f.Notifications)
	}
	st, _ := os.Stat(path)
	if err := Prune(path, keep, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if st2, _ := os.Stat(path); !st2.ModTime().Equal(st.ModTime()) {
		t.Error("Prune wrote with nothing to drop")
	}
	if err := Prune(path, Keep{Count: 1, For: keep.For}, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if f, _ := Load(path); len(f.Notifications) != 2 || f.Notifications[1].At != now.Add(4*time.Minute) {
		t.Fatalf("pruned to 1: %+v", f.Notifications)
	}
	if err := Prune(path, keep, now.Add(3*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if f, _ := Load(path); len(f.Notifications) != 1 || f.Notifications[0].ID != wait.ID {
		t.Fatalf("pruned past For: %+v", f.Notifications)
	}
}

func TestWindow(t *testing.T) {
	now := time.Date(2026, 11, 19, 9, 0, 0, 0, time.UTC)
	f := &File{}
	add := func(i int, waits bool) {
		f.Notifications = append(f.Notifications, Notification{ID: fmt.Sprintf("n%03d", i), At: now.Add(time.Duration(i) * time.Minute), Source: SourceRun, Title: "t", Acknowledge: waits})
	}
	for i := range 300 {
		add(i, i%2 == 0 && i < 200)
	}
	acked := now
	f.Notifications[0].AcknowledgedAt = &acked
	w := f.Window()
	if w.Count != 300 || w.Waiting != 99 || len(w.Notifications) != 100 {
		t.Fatalf("counts %d %d, %d in it", w.Count, w.Waiting, len(w.Notifications))
	}
	if w.Notifications[0].ID != "n002" || w.Notifications[49].ID != "n100" || w.Notifications[50].ID != "n250" || w.Notifications[99].ID != "n299" {
		t.Fatalf("the oldest waiting, then the newest: %s %s %s %s", w.Notifications[0].ID, w.Notifications[49].ID, w.Notifications[50].ID, w.Notifications[99].ID)
	}
	if w := (&File{}).Window(); w.Notifications == nil || w.Count != 0 {
		t.Fatalf("empty: %+v", w)
	}
}

func TestAddedInTimeOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notifications.json")
	base := time.Date(2026, 11, 19, 9, 0, 0, 0, time.UTC)
	var ticks atomic.Int64
	tick := func() time.Time { return base.Add(time.Duration(ticks.Add(1)) * time.Second) }
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 4 {
				if _, err := Add(path, Notification{Source: SourceSystem, Title: "n"}, tick, DefaultKeep); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	f, _ := Load(path)
	if len(f.Notifications) != 32 || !slices.IsSortedFunc(f.Notifications, func(a, b Notification) int { return a.At.Compare(b.At) }) ||
		!slices.IsSortedFunc(f.Notifications, func(a, b Notification) int { return strings.Compare(a.ID, b.ID) }) {
		t.Fatalf("not in the order written: %+v", f.Notifications)
	}
}

func clock(at time.Time) func() time.Time { return func() time.Time { return at } }

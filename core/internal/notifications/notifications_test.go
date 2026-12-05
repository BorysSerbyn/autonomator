package notifications

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestAddDeliverPrune(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notifications.json")
	now := time.Date(2026, 11, 19, 9, 0, 0, 0, time.UTC)
	old, _ := Add(path, Notification{Kind: KindFailure, Title: "old"}, now.Add(-40*24*time.Hour), DefaultKeep)
	a, err := Add(path, Notification{Kind: KindApp, Title: "a"}, now, DefaultKeep)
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
	for i := range DefaultKeep.Count + 5 {
		_, _ = Add(path, Notification{Kind: KindApp, Title: "n"}, now.Add(time.Duration(i)*time.Second), DefaultKeep)
	}
	if f, _ := Load(path); len(f.Notifications) != DefaultKeep.Count {
		t.Fatalf("kept %d, want %d", len(f.Notifications), DefaultKeep.Count)
	}
}

// Routines' notifications that older versions kept here are dropped.
func TestRetiredKindsDropped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notifications.json")
	old := `{"schemaVersion":1,"notifications":[{"id":"1","at":"2026-11-19T09:00:00Z","kind":"routine","title":"r"},` +
		`{"id":"2","at":"2026-11-19T09:00:00Z","kind":"failure","title":"f"}]}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	if f, err := Load(path); err != nil || len(f.Notifications) != 1 || f.Notifications[0].ID != "2" {
		t.Fatalf("%+v %v", f, err)
	}
}

// One waiting to be acknowledged waits until acknowledged, and is never
// pruned meanwhile; acknowledging an unknown one changes nothing.
func TestAcknowledge(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notifications.json")
	now := time.Date(2026, 11, 19, 9, 0, 0, 0, time.UTC)
	w, _ := Add(path, Notification{Kind: KindRun, Title: "Ana asked for the report", Body: "b", Acknowledge: true}, now.Add(-40*24*time.Hour), DefaultKeep)
	plain, _ := Add(path, Notification{Kind: KindFailure, Title: "r failed", Acknowledge: true}, now, DefaultKeep)
	if plain.Waiting() || !w.Waiting() {
		t.Fatalf("waiting: %+v %+v", w, plain)
	}
	for i := range DefaultKeep.Count + 5 {
		_, _ = Add(path, Notification{Kind: KindApp, Title: "n"}, now.Add(time.Duration(i)*time.Second), DefaultKeep)
	}
	f, _ := Load(path)
	if len(f.Notifications) != DefaultKeep.Count+1 || len(f.Waiting()) != 1 || f.Waiting()[0].ID != w.ID {
		t.Fatalf("kept %d, waiting %+v", len(f.Notifications), f.Waiting())
	}
	if _, err := Acknowledge(path, []string{w.ID, "nope"}, false, now); err == nil {
		t.Fatal("an unknown one acknowledged")
	}
	if f, _ := Load(path); len(f.Waiting()) != 1 {
		t.Fatal("a failed acknowledgement acknowledged")
	}
	done, err := Acknowledge(path, []string{w.ID}, false, now)
	if err != nil || len(done) != 1 || done[0].AcknowledgedAt == nil {
		t.Fatal(done, err)
	}
	if done, err := Acknowledge(path, []string{w.ID}, false, now); err != nil || len(done) != 0 {
		t.Fatal("acknowledged twice", done, err)
	}
	b, _ := Add(path, Notification{Kind: KindRun, Title: "b", Body: "b", Acknowledge: true}, now, DefaultKeep)
	c, _ := Add(path, Notification{Kind: KindRun, Title: "c", Body: "c", Acknowledge: true}, now, DefaultKeep)
	if done, _ := Acknowledge(path, nil, true, now); len(done) != 2 || done[0].ID != b.ID || done[1].ID != c.ID {
		t.Fatalf("all: %+v", done)
	}
	if f, _ := Load(path); len(f.Waiting()) != 0 {
		t.Fatal("still waiting")
	}
}

// What made each: the app's own (failure, app) is system; a routine's or
// hook's own (run) is run.
func TestSource(t *testing.T) {
	for kind, want := range map[string]string{KindFailure: SourceSystem, KindApp: SourceSystem, KindRun: SourceRun} {
		if got := (Notification{Kind: kind}).Source(); got != want {
			t.Errorf("%s: %s, want %s", kind, got, want)
		}
	}
}

// ListedNotification in one order: those waiting first, then the rest, each newest
// first; filtered by what waits, what's acknowledged, the source and what's
// pending (oldest first), and cut to a limit.
func TestList(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notifications.json")
	now := time.Date(2026, 11, 19, 9, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return now.Add(time.Duration(m) * time.Minute) }
	failed, _ := Add(path, Notification{Kind: KindFailure, Title: "r failed"}, at(0), DefaultKeep)
	oldWait, _ := Add(path, Notification{Kind: KindRun, Title: "old ask", Body: "b", Acknowledge: true}, at(1), DefaultKeep)
	update, _ := Add(path, Notification{Kind: KindApp, Title: "Updated"}, at(2), DefaultKeep)
	acked, _ := Add(path, Notification{Kind: KindRun, Title: "acked", Body: "b", Acknowledge: true}, at(3), DefaultKeep)
	newWait, _ := Add(path, Notification{Kind: KindRun, Title: "new ask", Body: "b", Acknowledge: true}, at(4), DefaultKeep)
	link, _ := Add(path, Notification{Kind: KindRun, Title: "PR", URL: "https://x.test/1"}, at(5), DefaultKeep)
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
	check("acknowledged", f.List(Filter{Acknowledged: true}, 0), acked)
	check("system", f.List(Filter{Source: SourceSystem}, 0), update, failed)
	check("run", f.List(Filter{Source: SourceRun}, 0), newWait, oldWait, link, acked)
	check("pending", f.List(Filter{Pending: true}, 0), oldWait, update, acked, newWait)
	check("limit", f.List(Filter{}, 3), newWait, oldWait, link)
	check("limit past the end", f.List(Filter{Source: SourceSystem}, 50), update, failed)
}

// What's kept follows Keep: the newest Count, none older than For, and
// every one waiting besides; Prune applies a lower Keep at once, and writes
// nothing when it drops nothing.
func TestKeep(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notifications.json")
	now := time.Date(2026, 11, 19, 9, 0, 0, 0, time.UTC)
	keep := Keep{Count: 3, For: 2 * 24 * time.Hour}
	wait, _ := Add(path, Notification{Kind: KindRun, Title: "ask", Body: "b", Acknowledge: true}, now.Add(-10*24*time.Hour), keep)
	for i := range 5 {
		_, _ = Add(path, Notification{Kind: KindApp, Title: "n"}, now.Add(time.Duration(i)*time.Minute), keep)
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

func TestImport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "copies.json")
	start := time.Date(2026, 11, 19, 9, 0, 0, 0, time.UTC)
	theirs := time.Date(2026, 11, 19, 8, 0, 0, 0, time.UTC)
	was := []Notification{
		{ID: "a", At: start.Add(-time.Second), Kind: KindRun, Title: "a", Run: "r1", Acknowledge: true, DeliveredAt: &theirs},
		{ID: "b", At: start, Kind: KindApp, Title: "b"},
		{ID: "c", At: start.Add(time.Nanosecond), Kind: KindApp, Title: "c"},
	}
	now := start.Add(time.Minute)
	if changed, err := Import(path, was, start, DefaultKeep, now); err != nil || !changed {
		t.Fatal(changed, err)
	}
	f, _ := Load(path)
	if len(f.Notifications) != 3 || f.Notifications[0].ID != "a" || f.Notifications[0].Run != "r1" || !f.Notifications[0].DeliveredAt.Equal(now) {
		t.Fatalf("kept as the remote made it, delivered here when it was made before the session: %+v", f.Notifications)
	}
	if f.Notifications[1].DeliveredAt == nil || f.Notifications[2].DeliveredAt != nil {
		t.Fatalf("only those made at or before the session start come delivered: %+v", f.Notifications)
	}
	if changed, err := Import(path, was, now, DefaultKeep, now.Add(time.Minute)); err != nil || changed {
		t.Fatal("importing again changed the copies", changed, err)
	}

	acked := was[0]
	acked.AcknowledgedAt = &now
	if changed, _ := Import(path, []Notification{acked}, time.Time{}, DefaultKeep, now); !changed {
		t.Fatal("the acknowledgement wasn't taken")
	}
	if n, _ := Get(path, "a"); n.Waiting() || !n.DeliveredAt.Equal(now) {
		t.Fatalf("acknowledged, keeping its own delivery: %+v", n)
	}
}

func TestSyncAndSettle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "copies.json")
	now := time.Date(2026, 11, 19, 9, 0, 0, 0, time.UTC)
	waits := func(id string) Notification {
		return Notification{ID: id, At: now.Add(-time.Hour), Kind: KindRun, Title: id, Body: "b", Acknowledge: true}
	}
	if _, err := Import(path, []Notification{waits("pruned"), waits("kept"), waits("settled")}, time.Time{}, DefaultKeep, now); err != nil {
		t.Fatal(err)
	}
	if changed, err := Sync(path, []Notification{waits("kept"), waits("settled")}, now, DefaultKeep, now); err != nil || !changed {
		t.Fatal(changed, err)
	}
	if n, _ := Get(path, "pruned"); n.Waiting() {
		t.Fatal("a copy the remote no longer has still waits")
	}
	if changed, _ := Settle(path, []string{"settled", "unknown"}, DefaultKeep, now); !changed {
		t.Fatal("settled nothing")
	}
	if n, _ := Get(path, "settled"); n.Waiting() {
		t.Fatal("settled, still waiting")
	}
	if changed, _ := Import(path, []Notification{waits("settled")}, time.Time{}, DefaultKeep, now); changed {
		t.Fatal("a late event cleared an acknowledgement")
	}
	if n, _ := Get(path, "kept"); !n.Waiting() {
		t.Fatal("one still waiting on the remote was acknowledged")
	}
}

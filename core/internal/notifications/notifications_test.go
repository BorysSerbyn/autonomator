package notifications

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

var t0 = time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)

func ids(list []ListedNotification) string {
	out := make([]string, len(list))
	for i, n := range list {
		out[i] = n.Title
	}
	return strings.Join(out, " ")
}

func added(t *testing.T, f *File, n Notification, at time.Time) Notification {
	t.Helper()
	n = New(n, at)
	if err := f.Admits(n); err != nil {
		t.Fatal(err)
	}
	n.ID = fmt.Sprint(len(f.Notifications))
	f.Notifications = append(f.Notifications, n)
	return n
}

func asks(title, hook string) Notification {
	return Notification{Source: SourceRun, Title: title, Body: "b", Acknowledge: true, Target: runstatus.Target{Hook: hook}}
}

func says(title string) Notification { return Notification{Source: SourceSystem, Title: title} }

func TestNewStampsAndAims(t *testing.T) {
	if a := New(says("a"), t0); !a.At.Equal(t0) {
		t.Fatalf("%+v", a)
	}
	system := New(Notification{Source: SourceSystem, Title: "x", Acknowledge: true, Target: runstatus.Target{URL: "https://example.com", Hook: "r"}}, t0)
	if system.Waiting() || system.URL != "" || system.Action != "show-run" || !system.Review {
		t.Fatalf("a system one: %+v", system)
	}
	if n := New(Notification{Source: SourceSystem, Title: "x", Target: runstatus.Target{Action: "show-updates"}}, t0); n.Action != "show-updates" {
		t.Fatalf("its own action: %+v", n)
	}
}

func TestValid(t *testing.T) {
	for _, bad := range []Notification{{Title: " "}, {Title: "x", Acknowledge: true, Body: " "}, {Title: "x", Target: runstatus.Target{URL: "file:///etc/passwd"}},
		{Title: "x", Target: runstatus.Target{URL: "https://"}}, {Title: "x", Target: runstatus.Target{URL: "https:example.com"}}} {
		if Valid(bad.Title, bad.Body, bad.URL, bad.Acknowledge) == nil {
			t.Errorf("valid: %+v", bad)
		}
	}
	if err := Valid("x", "y", "https://github.com/o/r/pull/1", true); err != nil {
		t.Fatal(err)
	}
}

func TestARunAsksForSoMany(t *testing.T) {
	f := &File{}
	for i := range MaxPerRun {
		added(t, f, Notification{Source: SourceRun, Title: fmt.Sprint(i), Target: runstatus.Target{Hook: "r", Run: "r/1"}}, t0)
	}
	if err := f.Admits(New(Notification{Source: SourceRun, Title: "more", Target: runstatus.Target{Hook: "r", Run: "r/1"}}, t0)); !errors.Is(err, ErrRunLimit) {
		t.Fatalf("past the run's limit: %v", err)
	}
	added(t, f, Notification{Source: SourceRun, Title: "next run", Target: runstatus.Target{Hook: "r", Run: "r/2"}}, t0)
	added(t, f, Notification{Source: SourceSystem, Title: "r failed", Target: runstatus.Target{Hook: "r", Run: "r/1"}}, t0)
}

func TestARoutineHasSoManyWaiting(t *testing.T) {
	f := &File{}
	var first Notification
	for i := range MaxWaiting {
		n := added(t, f, asks(fmt.Sprint(i), "scout"), t0)
		if i == 0 {
			first = n
		}
	}
	if err := f.Full("scout"); err == nil || !strings.Contains(err.Error(), "can't ask for more") {
		t.Fatalf("full: %v", err)
	}
	if err := f.Admits(New(asks("one more", "scout"), t0)); err == nil {
		t.Fatal("past the cap")
	}
	added(t, f, Notification{Source: SourceRun, Title: "plain", Target: runstatus.Target{Hook: "scout"}}, t0)
	added(t, f, asks("another routine's", "standup"), t0)
	if _, err := f.Acknowledge([]string{first.ID}, false, t0); err != nil || f.Full("scout") != nil {
		t.Fatalf("acknowledged one: %v %v", err, f.Full("scout"))
	}
}

func TestAcknowledge(t *testing.T) {
	f := &File{}
	ana, ben, plain := added(t, f, asks("ana", "r"), t0), added(t, f, asks("ben", "r"), t0), added(t, f, says("plain"), t0)
	if done, err := f.Acknowledge([]string{ana.ID, "nope"}, false, t0); err == nil || len(done) != 0 || len(f.Waiting()) != 2 {
		t.Fatalf("an unknown one: %v %v", done, err)
	}
	if done, err := f.Acknowledge([]string{ana.ID, ana.ID, plain.ID}, false, t0); err != nil || len(done) != 1 || done[0].ID != ana.ID {
		t.Fatalf("%+v %v", done, err)
	}
	if done, err := f.Acknowledge(nil, true, t0.Add(time.Hour)); err != nil || len(done) != 1 || done[0].ID != ben.ID {
		t.Fatalf("all: %+v %v", done, err)
	}
	if done, err := f.Acknowledge(nil, true, t0); err != nil || done == nil {
		t.Fatalf("nothing waiting is an empty list, never null: %v %v", done, err)
	}
	if n, _ := f.Get(ana.ID); !n.AcknowledgedAt.Equal(t0) {
		t.Fatalf("acknowledged again: %v", n.AcknowledgedAt)
	}
}

func TestListedInOneOrder(t *testing.T) {
	f := &File{}
	asked := added(t, f, asks("asked", "r"), t0.Add(-2*time.Hour))
	old := added(t, f, says("old"), t0.Add(-time.Hour))
	added(t, f, says("first"), t0)
	added(t, f, says("second"), t0)
	if got := ids(f.List(Filter{}, 0)); got != "asked second first old" {
		t.Fatalf("listed: %s", got)
	}
	if got := ids(f.List(Filter{Source: SourceRun}, 1)); got != "asked" {
		t.Fatalf("run, one: %s", got)
	}
	f.MarkDelivered([]string{old.ID, "gone"}, t0)
	if got := ids(f.List(Filter{Pending: true}, 0)); got != "asked first second" {
		t.Fatalf("pending: %s", got)
	}
	if _, err := f.Acknowledge([]string{asked.ID}, false, t0); err != nil {
		t.Fatal(err)
	}
	if got := ids(f.List(Filter{Pending: true}, 0)) + "|" + ids(f.List(Filter{Waiting: true}, 0)) + "|" + ids(f.List(Filter{Acknowledged: true}, 0)); got != "first second||asked" {
		t.Fatalf("pending|waiting|acknowledged: %s", got)
	}
}

func TestKeptAreTheRecentAndTheWaiting(t *testing.T) {
	f := &File{}
	keep := 30 * 24 * time.Hour
	waits := added(t, f, asks("waits", "r"), t0.Add(-60*24*time.Hour))
	added(t, f, says("old"), t0.Add(-31*24*time.Hour))
	added(t, f, says("ahead"), t0.Add(365*24*time.Hour))
	for i := range 3 {
		added(t, f, says(fmt.Sprint(i)), t0)
	}
	f.Prune(keep, t0)
	if got := ids(f.List(Filter{}, 0)); got != "waits ahead 2 1 0" {
		t.Fatalf("kept, a clock that ran ahead pinning nothing: %s", got)
	}
	if n := f.Notifications[3]; !n.At.Equal(t0) {
		t.Fatalf("its time changed: %v", n.At)
	}
	if _, err := f.Acknowledge([]string{waits.ID}, false, t0); err != nil {
		t.Fatal(err)
	}
	f.Prune(keep, t0)
	if got := ids(f.List(Filter{}, 0)); got != "ahead 2 1 0" {
		t.Fatalf("acknowledged, it ages out: %s", got)
	}
}

func TestARemotesCopy(t *testing.T) {
	f := &File{}
	old, live := New(asks("old", "r"), t0), New(says("live"), t0)
	old.ID, live.ID = "old", "live"
	f.Replayed([]Notification{old}, DefaultRetention, t0)
	f.Heard(live, DefaultRetention, t0)
	if got := ids(f.List(Filter{Pending: true}, 0)); got != "live" {
		t.Fatalf("replayed delivered, heard pending: %s", got)
	}
	f.MarkDelivered([]string{live.ID}, t0)
	acked := old
	acked.AcknowledgedAt = &t0
	theirs := t0.Add(time.Minute)
	live.DeliveredAt = &theirs
	f.Heard(acked, DefaultRetention, t0)
	f.Replayed([]Notification{live}, DefaultRetention, t0.Add(time.Hour))
	if l, _ := f.Get(live.ID); len(f.Notifications) != 1 || !l.DeliveredAt.Equal(t0) {
		t.Fatalf("the replay is the remote's whole set, delivered as it was here: %+v", f.Notifications)
	}
}

func TestReadable(t *testing.T) {
	for _, c := range []struct {
		n    Notification
		want runstatus.Target
	}{
		{Notification{Source: "kind"}, runstatus.Target{Action: "show-app"}},
		{Notification{Source: SourceRun, Target: runstatus.Target{Action: "new", URL: "https://example.com"}}, runstatus.Target{Action: "open-url", URL: "https://example.com"}},
		{Notification{Source: SourceRun, Target: runstatus.Target{Action: "open-url", URL: "file:///etc/passwd", Hook: "r"}}, runstatus.Target{Action: "show-run", Hook: "r", Review: true}},
		{Notification{Source: SourceRun, Target: runstatus.Target{Action: "show-run", Run: "r1"}}, runstatus.Target{Action: "show-app"}},
		{Notification{Source: SourceRun, Target: runstatus.Target{Action: "show-stream"}}, runstatus.Target{Action: "show-app"}},
		{Notification{Source: SourceRun, Target: runstatus.Target{Action: "show-updates"}}, runstatus.Target{Action: "show-updates"}},
	} {
		got := c.n.Readable()
		if got.Target != c.want || (got.Source != SourceRun && got.Source != SourceSystem) {
			t.Errorf("%+v: %+v", c.n, got)
		}
	}
}

func TestSystemBody(t *testing.T) {
	long := strings.Repeat("é", 300)
	if got := SystemBody(long); len([]rune(got)) != 240 || !strings.HasSuffix(got, "…") || SystemBody("short") != "short" {
		t.Fatalf("%q", got)
	}
}

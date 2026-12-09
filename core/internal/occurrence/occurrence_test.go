package occurrence

import (
	"errors"
	"slices"
	"testing"
	"time"
)

func at(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.ParseInLocation("2006-01-02 15:04", s, time.Local)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestASyntheticOccurrenceIsItsTime(t *testing.T) {
	due := time.Date(2026, 11, 19, 9, 20, 0, 0, time.Local)
	o := At("standup", Scheduled, due)
	if o.ID() != "schedule:2026-11-19T09:20:00" || !o.At().Equal(due) || o.Key() != Key(due) || o.Observed() != nil {
		t.Fatalf("got %s %s %s %v", o.ID(), o.At(), o.Key(), o.Observed())
	}
	in := o.Input()
	if len(in) != 3 || in["kind"] != Scheduled || in["id"] != o.ID() || in["at"] != due.Format(time.RFC3339) {
		t.Fatalf("input %v", in)
	}
}

func TestAnObservedBatch(t *testing.T) {
	now := at(t, "2026-11-19 09:20")
	older := Observed{ID: "1", Type: "k", Watcher: "w", At: now.Add(-time.Hour)}
	newer := Observed{ID: "2", Type: "k", Watcher: "w", At: now}
	o := Of("h", OnEvent, newer).With(Of("h", OnEvent, older))
	if o.ID() != "event:w:1" || o.Key() != "w:1" || !o.At().Equal(now) || len(o.Observed()) != 2 {
		t.Fatalf("got %s %s %s %v", o.ID(), o.Key(), o.At(), o.Observed())
	}
	fresh, stale := o.Split(now, 10*time.Minute)
	if fresh.Len() != 1 || fresh.Key() != "w:2" || stale.Len() != 1 || stale.Key() != "w:1" || stale.Hook() != "h" {
		t.Fatalf("split %+v %+v", fresh, stale)
	}
	var many []Observed
	for i := range MaxBatch + 5 {
		many = append(many, Observed{ID: string(rune('a' + i%26)), Watcher: "w", At: now})
	}
	if n := Of("h", OnEvent, many...).Len(); n != MaxBatch {
		t.Fatalf("a batch holds %d", n)
	}
}

func TestOnlyObservedEventsBatch(t *testing.T) {
	now := at(t, "2026-11-19 09:20")
	ev := Of("h", OnEvent, Observed{ID: "1", Watcher: "w", At: now})
	due := At("h", Scheduled, now.Add(time.Minute))
	if o := ev.With(due); o.Len() != 1 || !o.Clocked() || o.Observed() != nil {
		t.Fatalf("an event then a due time: %s %v", o.ID(), o.Observed())
	}
	if o := due.With(ev); o.Len() != 1 || o.Clocked() || o.Key() != "w:1" {
		t.Fatalf("a due time then an event: %s", o.ID())
	}
	if (Actual{}).Clocked() || !(Actual{}).Empty() {
		t.Fatal("an empty occurrence")
	}
}

func TestNext(t *testing.T) {
	if o, err := Schedule("20 9 * * 1-5").Next("s", at(t, "2026-11-20 10:00")); err != nil || o.At().Format("Mon 15:04") != "Mon 09:20" || o.Trigger() != Scheduled {
		t.Fatalf("Next = %+v %v", o, err)
	}
	if _, err := Schedule("nope").Next("s", time.Now()); err == nil || errors.Is(err, ErrNoFuture) {
		t.Fatalf("an invalid schedule: %v", err)
	}
	if _, err := Schedule("0 0 30 2 *").Next("s", time.Now()); !errors.Is(err, ErrNoFuture) {
		t.Fatalf("one that never comes: %v", err)
	}
	if _, err := Schedule("").Next("s", time.Now()); !errors.Is(err, ErrNoFuture) {
		t.Fatalf("none: %v", err)
	}
}

func TestReplay(t *testing.T) {
	l := Listening{
		Schedule:   "0 9 * * *",
		Since:      at(t, "2026-11-16 08:00"),
		Off:        []Span{{From: at(t, "2026-11-17 08:00"), To: at(t, "2026-11-19 08:00")}},
		Backfilled: []time.Time{at(t, "2026-11-01 12:00"), at(t, "2026-11-20 09:00"), at(t, "2026-11-21 12:00"), at(t, "2026-11-01 12:00")},
	}
	var got []string
	for o := range l.Replay("sheet", at(t, "2026-11-21 10:00")) {
		got = append(got, o.Trigger()+" "+o.At().Format("Jan 2 15:04"))
	}
	want := []string{"schedule Nov 21 09:00", "schedule Nov 20 09:00", "schedule Nov 19 09:00", "schedule Nov 16 09:00", "backfill Nov 1 12:00"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q", got)
	}
}

func TestReplayIsLazy(t *testing.T) {
	now := at(t, "2026-11-18 09:00")
	l := Listening{Schedule: "* * * * *", Since: now.Add(-14 * 24 * time.Hour)}
	n := 0
	for o := range l.Replay("p", now) {
		if n == 0 && !o.At().Equal(now) {
			t.Fatalf("newest %s", o.At())
		}
		if n++; n == 10 {
			break
		}
	}
	n = 0
	for range l.Replay("p", now) {
		n++
	}
	if n != 14*24*60 {
		t.Fatalf("%d occurrences", n)
	}
}

func TestListeningTurnsOffAndOn(t *testing.T) {
	l := Listening{Schedule: "0 9 * * *", Since: at(t, "2026-11-16 08:00")}
	l.Turn(false, at(t, "2026-11-17 08:00"))
	l.Turn(false, at(t, "2026-11-17 12:00"))
	l.Turn(true, at(t, "2026-11-19 08:00"))
	var got []string
	for o := range l.Replay("sheet", at(t, "2026-11-19 10:00")) {
		got = append(got, o.At().Format("Mon"))
	}
	if !slices.Equal(got, []string{"Thu", "Mon"}) {
		t.Fatalf("got %v", got)
	}
	l.Forget(at(t, "2026-11-20 00:00"))
	if len(l.Off) != 0 {
		t.Fatalf("kept %v", l.Off)
	}
}

package occurrence

import (
	"errors"
	"slices"
	"testing"
	"time"
)

func TestNewAndInput(t *testing.T) {
	at := time.Date(2026, 11, 19, 9, 20, 0, 0, time.Local)
	o := New(Schedule, at)
	if o.ID != "schedule:2026-11-19T09:20:00" || !o.At.Equal(at) {
		t.Fatalf("got %+v", o)
	}
	in := o.Input()
	if in["kind"] != Schedule || in["id"] != o.ID || in["at"] != at.Format(time.RFC3339) {
		t.Fatalf("input %v", in)
	}
	if _, ok := in["data"]; ok {
		t.Fatal("no data, no data key")
	}
}

func at(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.ParseInLocation("2006-01-02 15:04", s, time.Local)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestNext(t *testing.T) {
	if o, err := Next("20 9 * * 1-5", at(t, "2026-11-20 10:00")); err != nil || o.At.Format("Mon 15:04") != "Mon 09:20" || o.Trigger != Schedule { // Friday
		t.Fatalf("Next = %+v %v", o, err)
	}
	if _, err := Next("nope", time.Now()); err == nil || errors.Is(err, ErrNoFuture) {
		t.Fatalf("an invalid schedule: %v", err)
	}
	if _, err := Next("0 0 30 2 *", time.Now()); !errors.Is(err, ErrNoFuture) {
		t.Fatalf("one that never comes: %v", err)
	}
}

// A hook has no schedule: its occurrences are events that happened, so
// asking for its future is an error.
func TestHookHasNoFuture(t *testing.T) {
	if _, err := Future("", time.Now()); !errors.Is(err, ErrNoFuture) {
		t.Fatalf("Future: %v", err)
	}
	if _, err := Next("", time.Now()); !errors.Is(err, ErrNoFuture) {
		t.Fatalf("Next: %v", err)
	}
}

// A routine's past, newest first: its schedule's after Since, but not
// while it was off, and its backfilled times wherever they are, once each.
func TestPast(t *testing.T) {
	r := Routine{
		Schedule:   "0 9 * * *",
		Since:      at(t, "2026-11-16 08:00"), // Mon
		Off:        []Span{{From: at(t, "2026-11-17 08:00"), To: at(t, "2026-11-19 08:00")}},
		Backfilled: []time.Time{at(t, "2026-11-01 12:00"), at(t, "2026-11-20 09:00"), at(t, "2026-11-21 12:00"), at(t, "2026-11-01 12:00")},
	}
	var got []string
	for o := range r.Past(at(t, "2026-11-21 10:00")) {
		got = append(got, o.Trigger+" "+o.At.Format("Jan 2 15:04"))
	}
	want := []string{"schedule Nov 21 09:00", "schedule Nov 20 09:00", "schedule Nov 19 09:00", "schedule Nov 16 09:00", "backfill Nov 1 12:00"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q", got)
	}
}

// An every-minute schedule over two weeks is walked back without listing
// it, as far as the caller takes it.
func TestPastIsLazy(t *testing.T) {
	now := at(t, "2026-11-18 09:00")
	r := Routine{Schedule: "* * * * *", Since: now.Add(-14 * 24 * time.Hour)}
	n := 0
	for o := range r.Past(now) {
		if n == 0 && !o.At.Equal(now) {
			t.Fatalf("newest %s", o.At)
		}
		if n++; n == 10 {
			break
		}
	}
	n = 0
	for range r.Past(now) {
		n++
	}
	if n != 14*24*60 {
		t.Fatalf("%d occurrences", n)
	}
}

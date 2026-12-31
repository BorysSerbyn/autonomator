package occurrence

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

type listening struct {
	t     *testing.T
	l     Listener
	place Place
	last  time.Time
	off   bool
	ran   []time.Time
	came  []time.Time
	told  []string
}

func listeningTo(t *testing.T, trigger Trigger, since time.Time) *listening {
	x := &listening{t: t}
	if trigger.Schedule != "" {
		x.place.Listening = &Listening{Schedule: trigger.Schedule, Since: since}
	}
	x.l = Listener{Name: "x", Trigger: trigger, Stream: "pings",
		Listens: func() bool { return !x.off },
		Ran: func(since time.Time) time.Time {
			for _, at := range x.ran {
				if !at.After(x.last) {
					since = Later(since, at)
				}
			}
			return since
		},
		Heard: func(opened time.Time) bool {
			return slices.ContainsFunc(x.came, func(at time.Time) bool { return !at.Before(opened) })
		},
		Owed: func(missed Observed) bool { return !slices.Contains(x.told, missed.ID) },
	}
	return x
}

func (x *listening) hears(now string) {
	x.t.Helper()
	x.hearsAt(at(x.t, now))
}

func (x *listening) hearsAt(now time.Time) {
	x.t.Helper()
	tick := Tick{Since: x.last, At: now}
	if tick.ComesBack() {
		x.l.Back = tick.At
	}
	x.last = tick.At
	x.place = x.l.MovesOn(tick, x.place)
	if again := x.l.MovesOn(Tick{Since: tick.At, At: tick.At}, x.place); !reflect.DeepEqual(again, x.place) {
		x.t.Fatalf("at %s, a tick that brought nothing changed %+v to %+v", now, x.place, again)
	}
}

func (x *listening) owes() string {
	var out []string
	for _, at := range x.l.Owes(x.place) {
		out = append(out, at.Format("Mon 15:04"))
	}
	return strings.Join(out, "; ")
}

func (x *listening) runs() {
	x.ran = append(x.ran, x.l.Owes(x.place)...)
}

func (x *listening) gives(now, want string) {
	x.t.Helper()
	if x.hears(now); x.owes() != want {
		x.t.Fatalf("at %s it owes %q, want %q", now, x.owes(), want)
	}
	x.runs()
	if left := x.owes(); left != "" {
		x.t.Fatalf("at %s, what ran is still owed: %q", now, left)
	}
}

func (x *listening) stopsAndStarts() {
	x.place, x.last = *x.place.Kept(), time.Time{}
}

func (x *listening) through(from, to string) string {
	x.t.Helper()
	var out []string
	for now := at(x.t, from); !now.After(at(x.t, to)); now = now.Add(TickEvery) {
		x.hearsAt(now)
		for _, at := range x.l.Owes(x.place) {
			out = append(out, at.Format("Mon 15:04"))
		}
		x.runs()
		for _, ev := range x.l.NothingCame(x.place) {
			out = append(out, ev.Type+" "+ev.Data["from"].(string)[11:16]+"-"+ev.Data["until"].(string)[11:16]+" from "+ev.Stream)
			x.told = append(x.told, ev.ID)
		}
	}
	return strings.Join(out, "; ")
}

const weekdays = Schedule("20 9 * * 1-5")

func TestATimeIsOwedUntilItRan(t *testing.T) {
	x := listeningTo(t, Trigger{Schedule: weekdays}, at(t, "2026-11-18 09:00"))
	x.gives("2026-11-18 09:00", "")
	x.hears("2026-11-18 09:20")
	x.hears("2026-11-18 09:21")
	x.gives("2026-11-18 09:22", "Wed 09:20")
	x.gives("2026-11-18 09:23", "")
	x.gives("2026-11-23 09:25", "Mon 09:20")
}

func TestAStartTakesUpFromWhereItWas(t *testing.T) {
	x := listeningTo(t, Trigger{Schedule: weekdays}, at(t, "2026-11-18 09:22"))
	x.gives("2026-11-18 09:22", "")
	x = listeningTo(t, Trigger{Schedule: weekdays}, at(t, "2026-11-18 09:19"))
	x.gives("2026-11-18 09:22", "Wed 09:20")
}

func TestEachTimeItPassedIsOwedOnlyWhereEachRunCounts(t *testing.T) {
	x := listeningTo(t, Trigger{Schedule: weekdays}, at(t, "2026-11-18 08:00"))
	x.l.Keeps = 10
	x.gives("2026-11-18 08:00", "")
	x.gives("2026-11-20 09:21", "Wed 09:20; Thu 09:20; Fri 09:20")
	x.l.Keeps = 0
	x.gives("2026-11-26 09:21", "Thu 09:20")
}

func TestWhatWaitsAsItsTurnedOffIsOwedAndWhatComesThenIsnt(t *testing.T) {
	x := listeningTo(t, Trigger{Schedule: weekdays}, at(t, "2026-11-17 08:00"))
	x.l.Keeps = 10
	x.hears("2026-11-17 09:21")
	x.off = true
	x.hears("2026-11-17 09:30")
	x.gives("2026-11-18 09:21", "Tue 09:20")
	if x.hears("2026-11-18 09:22"); x.place.Listening != nil {
		t.Fatal("it keeps its place")
	}
	x.off = false
	x.gives("2026-11-18 09:23", "")
	x.gives("2026-11-19 09:21", "Thu 09:20")
}

func TestTurnedOffWhileTheAppIsStoppedItOwesOnlyWhatItHadHeard(t *testing.T) {
	x := listeningTo(t, Trigger{Schedule: weekdays}, at(t, "2026-11-17 08:00"))
	x.l.Keeps = 10
	x.hears("2026-11-17 09:21")
	stopped := x.last
	x.stopsAndStarts()
	x.last, x.off = stopped, true
	x.gives("2026-11-18 09:21", "Tue 09:20")
}

func TestAnotherScheduleIsHeardFromTheTickBefore(t *testing.T) {
	x := listeningTo(t, Trigger{Schedule: "0 3 * * *"}, at(t, "2026-11-18 01:00"))
	x.gives("2026-11-18 03:01", "Wed 03:00")
	x.gives("2026-11-18 09:19", "")
	x.l.Trigger.Schedule = weekdays
	if _, late := x.place.Overdue("x", weekdays, at(t, "2026-11-18 15:00"), time.Minute); late {
		t.Fatal("late by a schedule it hasn't heard the clock on yet")
	}
	x.gives("2026-11-18 09:21", "Wed 09:20")
}

func TestWhatWaitsOnTheScheduleBeforeIsOwedBeforeWhatComesOnTheNext(t *testing.T) {
	x := listeningTo(t, Trigger{Schedule: "0 3 * * *"}, at(t, "2026-11-18 01:00"))
	x.hears("2026-11-18 03:01")
	x.l.Trigger.Schedule = weekdays
	x.hears("2026-11-18 09:19")
	x.gives("2026-11-18 09:21", "Wed 03:00")
	x.gives("2026-11-18 09:22", "Wed 09:20")
}

func TestAClockSetBackIsFollowed(t *testing.T) {
	x := listeningTo(t, Trigger{Schedule: weekdays}, at(t, "2026-11-18 08:00"))
	x.gives("2027-11-18 09:21", "Thu 09:20")
	x.gives("2027-11-20 09:21", "Fri 09:20")
	x.gives("2026-11-18 09:00", "")
	x.gives("2026-11-18 09:21", "Wed 09:20")
	x.gives("2026-11-18 08:00", "")
	x.gives("2026-11-18 09:21", "")
	x.gives("2026-11-19 09:21", "Thu 09:20")
}

func TestItIsOverdueOnceTheClockStops(t *testing.T) {
	x := listeningTo(t, Trigger{Schedule: weekdays}, at(t, "2026-11-18 08:00"))
	x.gives("2026-11-18 08:00", "")
	for now, want := range map[string]bool{"2026-11-18 09:21": false, "2026-11-18 09:23": true} {
		if since, late := x.place.Overdue("x", weekdays, at(t, now), 2*time.Minute); late != want {
			t.Fatalf("at %s it's late: %v, since %s", now, late, since)
		}
	}
}

func TestAWindowThatClosesUnheardIsMissedOnce(t *testing.T) {
	x := listeningTo(t, Trigger{Expect: Expectation{Schedule: "0 3 * * *", Grace: time.Hour}}, time.Time{})
	gives := func(from, to, want string) {
		t.Helper()
		if got := x.through(from, to); got != want {
			t.Fatalf("from %s to %s it gave %q, want %q", from, to, got, want)
		}
	}
	heard := func(when string) { x.came = append(x.came, at(t, when)) }
	const missed = "missed 03:00-04:00 from pings"

	gives("2026-11-18 02:30", "2026-11-18 05:00", missed)

	gives("2026-11-19 02:30", "2026-11-19 03:10", "")
	heard("2026-11-19 03:10")
	gives("2026-11-19 03:10", "2026-11-19 05:00", "")

	heard("2026-11-20 02:59")
	gives("2026-11-20 02:30", "2026-11-20 05:00", missed)

	gives("2026-11-22 01:00", "2026-11-22 02:00", "")
	gives("2026-11-22 08:00", "2026-11-22 08:30", "")
	heard("2026-11-22 08:30")
	gives("2026-11-22 08:30", "2026-11-22 10:00", "")

	gives("2026-11-25 08:00", "2026-11-25 10:00", missed)

	x.off = true
	gives("2026-11-26 02:00", "2026-11-26 03:30", "")
	x.off = false
	gives("2026-11-26 03:30", "2026-11-26 05:00", "")
	gives("2026-11-27 02:30", "2026-11-27 05:00", missed)

	gives("2026-11-27 02:30", "2026-11-27 05:00", "")
	gives("2026-11-28 02:30", "2026-11-28 05:00", missed)
}

func TestAWindowThatClosedUnheardIsStillMissedAfterARestart(t *testing.T) {
	x := listeningTo(t, Trigger{Expect: Expectation{Schedule: "0 * * * *", Grace: 10 * time.Minute}}, time.Time{})
	for now := at(t, "2026-11-18 02:59"); now.Before(at(t, "2026-11-18 03:12")); now = now.Add(TickEvery) {
		x.hearsAt(now)
	}
	x.stopsAndStarts()
	if got := x.through("2026-11-18 08:30", "2026-11-18 08:40"); got != "missed 03:00-03:10 from pings" {
		t.Fatalf("got %q", got)
	}
}

func TestEveryLandsOnFixedSlots(t *testing.T) {
	x := listeningTo(t, Trigger{Schedule: "@every 2m"}, at(t, "2026-11-18 08:59"))
	if got := x.through("2026-11-18 09:00", "2026-11-18 09:09"); got != "Wed 09:00; Wed 09:02; Wed 09:04; Wed 09:06; Wed 09:08" {
		t.Fatalf("got %q", got)
	}
	x = listeningTo(t, Trigger{Expect: Expectation{Schedule: "@every 1h", Grace: 10 * time.Minute}}, time.Time{})
	got := x.through("2026-11-18 01:30", "2026-11-18 03:05")
	x.came = append(x.came, at(t, "2026-11-18 03:05"))
	got += "; " + x.through("2026-11-18 03:05", "2026-11-18 05:00")
	if want := "missed 02:00-02:10 from pings; missed 04:00-04:10 from pings"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestATickIsReadBackAsItWasSaid(t *testing.T) {
	now := time.Now().Round(0)
	for _, tick := range []Tick{{At: now}, {Since: now.Add(-TickEvery), At: now}} {
		if got, ok := TickOf(Observed{Type: Ticked, Data: tick.Data()}); !ok || !got.At.Equal(tick.At) || !got.Since.Equal(tick.Since) {
			t.Fatalf("%+v came back %+v, %v", tick, got, ok)
		}
	}
}

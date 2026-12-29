package occurrence

import (
	"slices"
	"strings"
	"testing"
	"time"
)

type listening struct {
	t      *testing.T
	l      Listener
	place  Place
	last   time.Time
	stood  Standing
	filed  []Observed
	passed []time.Time
	held   []time.Time
}

func listeningTo(t *testing.T, trigger Trigger, resumes time.Time) *listening {
	x := &listening{t: t, stood: Ready, place: Place{Listening: &Listening{Schedule: trigger.Schedule, Since: resumes}}}
	x.l = Listener{Name: "x", Trigger: trigger, Stream: "pings", Standing: func() Standing { return x.stood }, Resumes: func(since time.Time) time.Time { return since },
		Recorded: func(missed Observed, _ time.Time) bool {
			return slices.ContainsFunc(x.filed, func(e Observed) bool { return e.ID == missed.ID })
		}}
	return x
}

func (x *listening) hears(now time.Time) Actual {
	x.t.Helper()
	is := x.l.Hears(Tick{Since: x.last, At: now}, x.place)
	x.place, x.held = is.Place, is.Passed
	if again := x.l.Hears(Tick{Since: now, At: now}, x.place); again.Place != x.place {
		x.t.Fatalf("at %s, a tick that brought nothing changed %+v to %+v", now, x.place, again.Place)
	}
	x.last = now
	return is.Due
}

func (x *listening) files(occ Actual) Actual {
	x.t.Helper()
	x.passed = x.held
	if evs := occ.Observed(); len(evs) > 0 {
		x.filed, x.place = append(x.filed, evs...), x.place.FiledEvents(evs)
	} else if !occ.Empty() {
		x.place, x.passed = x.l.FiledTime(occ.At(), x.place)
	}
	if again := x.l.Hears(Tick{Since: x.last, At: x.last}, x.place).Due; !occ.Empty() && !again.Empty() {
		x.t.Fatalf("at %s, what's filed already comes due again: %v", x.last, again)
	}
	return occ
}

func (x *listening) tick(now string) string {
	x.t.Helper()
	return x.texts(x.files(x.hears(at(x.t, now))))
}

func (x *listening) texts(occ Actual) string {
	var out []string
	if evs := occ.Observed(); len(evs) > 0 {
		out = append(out, evs[0].Type+" "+evs[0].Data["from"].(string)[11:16]+"-"+evs[0].Data["until"].(string)[11:16]+" from "+evs[0].Stream)
	} else if !occ.Empty() {
		out = append(out, occ.At().Format("Mon 15:04"))
	}
	for _, at := range x.passed {
		out = append(out, "not "+at.Format("Mon 15:04"))
	}
	return strings.Join(out, "; ")
}

func (x *listening) through(from, to string) string {
	x.t.Helper()
	var out []string
	for now := at(x.t, from); !now.After(at(x.t, to)); now = now.Add(TickEvery) {
		if got := x.texts(x.files(x.hears(now))); got != "" {
			out = append(out, got)
		}
	}
	return strings.Join(out, "; ")
}

func (x *listening) gives(now, want string) {
	x.t.Helper()
	if got := x.tick(now); got != want {
		x.t.Fatalf("at %s it gave %q, want %q", now, got, want)
	}
}

const weekdays = Schedule("20 9 * * 1-5")

func TestATimeComesDueOnce(t *testing.T) {
	x := listeningTo(t, Trigger{Schedule: weekdays}, at(t, "2026-11-18 09:00"))
	x.gives("2026-11-18 09:00", "")
	x.gives("2026-11-18 09:20", "Wed 09:20")
	x.gives("2026-11-18 09:21", "")
	x.gives("2026-11-23 09:25", "Mon 09:20")
}

func TestAStartTakesUpFromWhereItResumes(t *testing.T) {
	x := listeningTo(t, Trigger{Schedule: weekdays}, at(t, "2026-11-18 09:22"))
	x.gives("2026-11-18 09:22", "")
	x = listeningTo(t, Trigger{Schedule: weekdays}, at(t, "2026-11-18 09:19"))
	x.gives("2026-11-18 09:22", "Wed 09:20")
}

func TestATimeComesDueUntilItsRunIsFiled(t *testing.T) {
	x := listeningTo(t, Trigger{Schedule: "*/10 * * * *"}, at(t, "2026-11-18 08:55"))
	x.l.Keeps = 10
	for now, waits := range map[string]string{"2026-11-18 09:01": "Wed 09:00", "2026-11-18 09:02": "Wed 09:00", "2026-11-18 09:11": "Wed 09:10"} {
		if due := x.texts(x.hears(at(t, now))); due != waits {
			t.Fatalf("at %s it's %q that waits, want %q", now, due, waits)
		}
	}
	x.gives("2026-11-18 09:12", "Wed 09:10; not Wed 09:00")
	x.gives("2026-11-18 09:13", "")
}

func TestEveryTimeItPassesIsTold(t *testing.T) {
	x := listeningTo(t, Trigger{Schedule: weekdays}, at(t, "2026-11-18 08:00"))
	x.l.Keeps = 10
	x.gives("2026-11-18 08:00", "")
	x.gives("2026-11-20 09:21", "Fri 09:20; not Thu 09:20; not Wed 09:20")
	x.l.Keeps = 0
	x.gives("2026-11-26 09:21", "Thu 09:20")
}

func TestWhatComesWhileItsHeldIsPassedAndWhatComesWhileItsOffIsNot(t *testing.T) {
	for _, c := range []struct {
		stood Standing
		keeps int
		gives string
	}{{Off, 10, ""}, {Held, 10, "not Wed 09:20; not Tue 09:20"}, {Held, 0, ""}} {
		x := listeningTo(t, Trigger{Schedule: weekdays}, at(t, "2026-11-17 08:00"))
		x.stood, x.l.Keeps = c.stood, c.keeps
		x.gives("2026-11-17 09:00", "")
		x.gives("2026-11-18 09:21", c.gives)
		if kept := x.place.Listening != nil; kept != (c.stood == Held) {
			t.Fatalf("standing %d, it keeps its place: %v", c.stood, kept)
		}
		x.stood = Ready
		x.gives("2026-11-18 09:22", "")
		x.gives("2026-11-19 09:21", "Thu 09:20")
	}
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

func TestAClockSetBackIsFollowed(t *testing.T) {
	x := listeningTo(t, Trigger{Schedule: weekdays}, at(t, "2026-11-18 08:00"))
	x.gives("2027-11-18 09:21", "Thu 09:20")
	x.gives("2026-11-18 09:00", "")
	x.gives("2026-11-18 09:21", "Wed 09:20")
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
	heard := func(when time.Time) { x.place = x.place.Heeds("x", x.l.Trigger.Expect, when) }
	const missed = "missed 03:00-04:00 from pings"

	gives("2026-11-18 02:30", "2026-11-18 05:00", missed)

	gives("2026-11-19 02:30", "2026-11-19 03:10", "")
	heard(at(t, "2026-11-19 03:10"))
	heard(at(t, "2026-11-19 03:20"))
	gives("2026-11-19 03:10", "2026-11-19 05:00", "")

	heard(at(t, "2026-11-20 02:59"))
	gives("2026-11-20 02:30", "2026-11-20 05:00", missed)

	gives("2026-11-21 02:30", "2026-11-21 04:00", "")
	heard(at(t, "2026-11-21 04:00").Add(-time.Second))
	gives("2026-11-21 04:00", "2026-11-21 05:00", "")

	gives("2026-11-22 01:00", "2026-11-22 02:00", "")
	gives("2026-11-22 08:00", "2026-11-22 08:30", "")
	heard(at(t, "2026-11-22 08:30"))
	gives("2026-11-22 08:30", "2026-11-22 10:00", "")

	gives("2026-11-25 08:00", "2026-11-25 10:00", missed)

	x.stood = Off
	gives("2026-11-26 02:00", "2026-11-26 03:30", "")
	x.stood = Ready
	gives("2026-11-26 03:30", "2026-11-26 05:00", "")
	gives("2026-11-27 02:30", "2026-11-27 05:00", missed)
}

func TestEveryLandsOnFixedSlots(t *testing.T) {
	x := listeningTo(t, Trigger{Schedule: "@every 2m"}, at(t, "2026-11-18 08:59"))
	if got := x.through("2026-11-18 09:00", "2026-11-18 09:09"); got != "Wed 09:00; Wed 09:02; Wed 09:04; Wed 09:06; Wed 09:08" {
		t.Fatalf("got %q", got)
	}
	x = listeningTo(t, Trigger{Expect: Expectation{Schedule: "@every 1h", Grace: 10 * time.Minute}}, time.Time{})
	got := x.through("2026-11-18 01:30", "2026-11-18 03:05")
	x.place = x.place.Heeds("x", x.l.Trigger.Expect, at(t, "2026-11-18 03:05"))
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

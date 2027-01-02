//go:build unix

package engine

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func clockReads(t *testing.T, a *App, at, back time.Time) {
	t.Helper()
	must(t, a.writes(&changeOf[*clockStream]{a.graph.clock(), func(w looper.Write, n *clockStream) error {
		return n.ticked.Holds(w, timeRead{at: at, hadItsTurn: at, back: back})
	}}))
}

func TestAnEventFromBeforeItWasResumedIsntActedOn(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
	addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook+"each-run: stands-alone\n", "cat >> got.jsonl\n")
	p := listen(t, a)
	wasOnSince(t, a, "open-meet", time.Now().Add(-time.Hour))
	setEnabled(t, a, "open-meet", false)
	paused := time.Now().Add(-time.Minute)
	setEnabled(t, a, "open-meet", true)
	hear(p, "cal", event("paused", "meeting.started", paused), event("resumed", "meeting.started", time.Now()))
	if ran := gotEvents(a, "open-meet"); !slices.Equal(ran, []string{"resumed"}) {
		t.Fatalf("it ran for %q", ran)
	}
	if gaps := ok(asked(a).Gaps("open-meet", time.Now()))(t); len(gaps) != 0 {
		t.Fatalf("its gaps: %+v", gaps)
	}
}

func TestATimeThatsHeldUpAsItsScheduleIsEditedRunsOnceItCan(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "failed", "program.yaml", "executable: ./act\nwrites: false\n", "exit 1\n")
	addOnEvents(t, a, "sheet", "program.yaml", "executable: ./act\nwrites: false\nrelies-on: [failed]\n"+hourly, "echo >> ran\n")
	setEnabled(t, a, "sheet", true)
	recordRun(a, occurrence.At("failed", occurrence.Manual, time.Now()), runstatus.Run{StartedAt: time.Now(), FinishedAt: new(time.Now()), Outcome: runstatus.OutcomeFailed})
	tick, n := ticksOf(t, a), a.graph.automation("sheet")
	tick(hoursAgo(3).Add(-time.Minute))
	tick(hoursAgo(3))
	tick(hoursAgo(3).Add(time.Minute))
	if waits := n.waits(); len(waits) != 1 || !waits[0].At().Equal(hoursAgo(3)) {
		t.Fatalf("held up: %+v", waits)
	}
	_ = ok(asked(a).SetSetting("automations.sheet.schedule", "30 * * * *"))(t)
	recordRun(a, occurrence.At("failed", occurrence.Manual, time.Now()), runstatus.Run{StartedAt: time.Now(), FinishedAt: new(time.Now()), Outcome: runstatus.OutcomeSuccess})
	waitUntil(t, "its run", func() bool { return n.lastRun() != nil && n.lastRun().Outcome == runstatus.OutcomeSuccess })
	runs := ok(history.List(a.Layout.History(), history.Filter{Hook: "sheet"}))(t)
	if len(n.waits()) != 0 || len(runs) != 1 || runs[0].Occurrence != occurrence.Key(hoursAgo(3)) {
		t.Fatalf("still waiting: %+v, on record: %+v", n.waits(), runs)
	}
}

func TestWhatCameDueWhileTheAppWasOffIsOwedThoughItsFileIsReadLate(t *testing.T) {
	c := runsHourly(t, hourly)
	c.at(hoursAgo(5).Add(-time.Minute))
	since := c.a.graph.automation("sheet").sinceWhenOn()
	c.a.graph.savedAtStop()
	back := awayFor["missing"](t, c.a)
	c.a = c.a.reloaded(t)
	c.starts()
	c.a.graph.savedAtStop()
	back()
	c.a = c.a.reloaded(t)
	c.starts()
	if is := c.a.graph.automation("sheet").sinceWhenOn(); !is.Equal(since) {
		t.Fatalf("on since %s, was %s", is, since)
	}
	c.goes()
	c.at(hoursAgo(3).Add(time.Minute))
	c.p.a.graph.Going.Wait()
	c.has(hours(3), hours(5, 4))
}

func TestAClockSetBackIsFollowed(t *testing.T) {
	a := testApp(t)
	trustedProgram(t, a, "sheet", "schedule: \"0 * * * *\"\n", "true\n")
	setEnabled(t, a, "sheet", true)
	tick, n := ticksOf(t, a), a.graph.automation("sheet")
	ahead := time.Now().AddDate(1, 0, 0).Truncate(time.Hour)
	for _, at := range []time.Time{ahead, ahead.Add(time.Hour)} {
		tick(at)
	}
	wasOnSince(t, a, "sheet", ahead)
	tick(hoursAgo(5).Add(-time.Minute))
	tick(hoursAgo(5).Add(time.Minute))
	if since := n.sinceWhenOn(); !since.Equal(hoursAgo(5).Add(-time.Minute)) {
		t.Fatalf("on since %s", since)
	}
	runs := ok(history.List(a.Layout.History(), history.Filter{Hook: "sheet"}))(t)
	if !slices.ContainsFunc(runs, func(r history.Summary) bool { return r.Occurrence == occurrence.Key(hoursAgo(5)) }) {
		t.Fatalf("its time didn't come: %+v", runs)
	}
}

func TestAWindowIsMissedOnceItClosesWithNothingHeard(t *testing.T) {
	day := time.Now().AddDate(0, 0, -2)
	at := func(hour, minute int) time.Time {
		return time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, time.Local)
	}
	up, once := at(0, 0).AddDate(0, 0, -5), "0 3 "+day.Format("2 1")+" *"
	for what, c := range map[string]struct {
		schedule, grace string
		since, back     time.Time
		came            time.Time
		now             time.Time
		missed, twice   bool
	}{
		"it's still open":                          {once, "1h", up, up, time.Time{}, at(3, 59), false, false},
		"nothing came":                             {once, "1h", up, up, time.Time{}, at(4, 1), true, false},
		"one came in it":                           {once, "1h", up, up, at(3, 10), at(4, 1), false, false},
		"one came before it":                       {once, "1h", up, up, at(2, 59), at(4, 1), true, false},
		"it's on since it opened":                  {once, "1h", at(3, 1), up, time.Time{}, at(4, 1), false, false},
		"the app is just back":                     {once, "1h", up, at(8, 0), time.Time{}, at(8, 30), false, false},
		"the app is back for as long as its grace": {once, "1h", up, at(8, 0), time.Time{}, at(9, 1), true, false},
		"it was told":                              {once, "1h", up, up, time.Time{}, at(4, 1), true, true},
		"it opened before all that's kept":         {once, "1h", up.AddDate(0, 0, -30), up.AddDate(0, 0, -30), time.Time{}, at(3, 30).Add(streams.SeenFor), false, false},
		"it was open for longer than that":         {once, "240h", up, up, time.Time{}, at(3, 30).AddDate(0, 0, 10), true, false},
	} {
		t.Run(what, func(t *testing.T) {
			a := testApp(t)
			addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "true\n")
			addOnEvents(t, a, "check", "program.yaml", recordingHook+"expect: {schedule: \""+c.schedule+"\", grace: "+c.grace+"}\n", "true\n")
			wasOnSince(t, a, "check", c.since)
			if !c.came.IsZero() {
				cameOn(t, a, "cal", occurrence.Observed{ID: "1", Type: "meeting.started", At: c.came})
			}
			clockReads(t, a, c.now, c.back)
			n := a.graph.automation("check")
			missed, some := n.nothingCame(c.now)
			if some != c.missed {
				t.Fatalf("missed: %v, %+v", some, missed)
			}
			if c.twice {
				recordRun(a, occurrence.Of("check", occurrence.OnEvent, missed), runstatus.Run{StartedAt: time.Now(), FinishedAt: new(time.Now()), Outcome: runstatus.OutcomeSuccess})
				if _, again := n.nothingCame(c.now); again {
					t.Fatal("told again")
				}
			}
		})
	}
}

func TestWhereAnEarlierVersionWasOnTheClockSaysSinceWhenItsOnAndWhatItStillOwedGetsItsLine(t *testing.T) {
	type fields = map[string]any
	a, ago := testApp(t), hoursAgo
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "true\n")
	addOnEvents(t, a, "hears", "routine.yaml", recordingHook, "true\n")
	addOnEvents(t, a, "expects", "routine.yaml", recordingHook+"expect: {schedule: \"0 * * * *\", grace: 10m}\neach-run: stands-alone\n", "true\n")
	for name, each := range map[string]string{"hourly": "", "off": "", "edited": "", "each edited": "each-run: stands-alone\n"} {
		addOnEvents(t, a, strings.ReplaceAll(name, " ", "-"), "routine.yaml", "executable: ./act\nwrites: false\nschedule: \"0 * * * *\"\n"+each, "true\n")
	}
	setEnabled(t, a, "off", false)
	a.graph.savedAtStop()
	trusted := a.graph.automation("hears").trusted.Load().TrustedAt
	recordRun(a, occurrence.At("each-edited", occurrence.OnEvent, ago(7)), runstatus.Run{StartedAt: ago(7), FinishedAt: new(ago(7)), Outcome: runstatus.OutcomeSuccess})
	wasDaily := fields{"listening": fields{"schedule": "0 */1 * * *", "since": ago(9), "until": ago(4)}, "upTo": ago(4)}
	for name, clock := range map[string]fields{
		"hourly":      {"listening": fields{"schedule": "0 * * * *", "since": ago(9)}, "upTo": ago(2)},
		"off":         {"listening": fields{"schedule": "0 * * * *", "since": ago(9), "until": ago(4)}, "upTo": ago(2)},
		"edited":      wasDaily,
		"each-edited": wasDaily,
		"expects":     {"expected": ago(3), "missed": []time.Time{ago(6), ago(5), ago(3)}, "upTo": ago(2)},
	} {
		must(t, editsState(a.Layout, name, "clock", func(fields) fields { return clock }))
	}
	for _, name := range []string{"hourly", "off", "expects", "hears", "edited", "each-edited"} {
		must(t, editsState(a.Layout, name, "onSince", func(*occurrence.OnSince) *occurrence.OnSince { return nil }))
	}
	for range 2 {
		must(t, eachIsOnSince(&App{Layout: a.Layout}, nil))
	}
	b := a.reloaded(t)
	for name, since := range map[string]time.Time{"hourly": ago(9), "off": {}, "expects": ago(3), "hears": trusted, "edited": ago(4), "each-edited": ago(4)} {
		if is := b.graph.automation(name).sinceWhenOn(); !is.Equal(since) {
			t.Errorf("%s is on since %s, want %s", name, is, since)
		}
	}
	wasEdited, wasOff := "not run: its schedule was edited while it waited for its turn", "not run: it was turned off while it waited for its turn"
	for name, want := range map[string][]string{
		"hourly":      nil,
		"hears":       nil,
		"off":         {occurrence.Key(ago(4)) + " " + wasOff},
		"edited":      {occurrence.Key(ago(4)) + " " + wasEdited},
		"each-edited": {occurrence.Key(ago(6)) + " " + wasEdited, occurrence.Key(ago(5)) + " " + wasEdited, occurrence.Key(ago(4)) + " " + wasEdited},
		"expects":     {"cal:missed:" + occurrence.Key(ago(6)) + " " + cutByTheStop, "cal:missed:" + occurrence.Key(ago(5)) + " " + cutByTheStop, "cal:missed:" + occurrence.Key(ago(3)) + " " + cutByTheStop},
	} {
		var lines []string
		for _, r := range ok(history.List(b.Layout.History(), history.Filter{Hook: name}))(t) {
			if r.Outcome != runstatus.OutcomeSuccess {
				lines = append(lines, r.Occurrence+" "+r.Reason)
			}
		}
		if slices.Sort(lines); !slices.Equal(lines, want) {
			t.Errorf("%s: %q, want %q", name, lines, want)
		}
	}
}

func TestEachWindowNothingCameInRunsOnceWhatHeldItUpIsWellOrGetsItsLineAtAStop(t *testing.T) {
	for _, stops := range []bool{false, true} {
		t.Run(fmt.Sprintf("the app stops first: %t", stops), func(t *testing.T) {
			a := testApp(t)
			addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
			addOnEvents(t, a, "expects", "program.yaml", recordingHook+"expect: {schedule: \"0 * * * *\", grace: 10m}\nstaleness: 24h\neach-run: stands-alone\n", "cat >> got.jsonl\n")
			p, n := listen(t, a), a.graph.automation("expects")
			wasOnSince(t, a, "expects", hoursAgo(5).Add(-time.Minute))
			tick := ticksOn(t, p)
			tick(hoursAgo(6))
			ok(asked(a).SetEnabled(Streams, "cal", false))(t)
			var want []string
			for _, at := range []int{5, 4, 3} {
				for after := time.Duration(0); after <= 11*time.Minute; after += time.Minute {
					tick(hoursAgo(at).Add(after))
				}
				p.a.graph.Going.Wait()
				p.a.graph.Going.Wait()
				want = append(want, "missed:"+occurrence.Key(hoursAgo(at)))
			}
			if waits := n.waits(); len(waits) != 3 {
				t.Fatalf("waiting: %+v", waits)
			}
			if stops {
				a.graph.RunsUnder(stopped(t))
				p.stop()
			} else {
				ok(asked(a).SetEnabled(Streams, "cal", true))(t)
				waitUntil(t, "its runs", func() bool { return len(gotEvents(a, "expects")) == 3 && !a.graph.runsOrWillRun("expects") })
			}
			outcomes, events := ranFor(t, a, "expects")
			if !slices.Equal(events, want) || outcomes[runstatus.OutcomeStopped] != map[bool]int{true: 3}[stops] || len(outcomes) != 1 {
				t.Errorf("%v for %q, want %q", outcomes, events, want)
			}
		})
	}
}

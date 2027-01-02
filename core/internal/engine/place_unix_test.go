//go:build unix

package engine

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type onTheClock struct {
	t    *testing.T
	a    *App
	p    *pipeline
	tick func(time.Time)
}

func runsHourly(t *testing.T, front string) *onTheClock {
	t.Helper()
	a := testApp(t)
	addOnEvents(t, a, "sheet", "program.yaml", "executable: ./act\nwrites: false\neach-run: stands-alone\n"+front, "echo \"$PA_FOR\" >> ran\n"+untilExists("go"))
	setEnabled(t, a, "sheet", true)
	wasOnSince(t, a, "sheet", hoursAgo(5).Add(-time.Minute))
	a.graph.savedAtStop()
	c := &onTheClock{t: t, a: a}
	c.starts()
	return c
}

func (c *onTheClock) starts() {
	c.p = pipelineOf(c.t, c.a)
	c.tick = ticksOn(c.t, c.p)
}

func (c *onTheClock) dies() {
	c.t.Helper()
	dead := c.a.graph
	c.a = c.a.reloaded(c.t)
	dead.inside().Only(func(x looper.Thing) bool { return x == looper.Thing(dead.theApp()) })
	c.starts()
}

func (c *onTheClock) at(now time.Time) {
	c.t.Helper()
	c.tick(now)
	waitUntil(c.t, "the time read", func() bool {
		return !c.p.a.graph.inside().Busy("read the time")
	})
}

func (c *onTheClock) goes() {
	writeFile(c.t, filepath.Join(c.a.Layout.ProgramData("sheet"), "go"), "")
}

func (c *onTheClock) ran() (times []string) {
	b, _ := os.ReadFile(filepath.Join(c.a.Layout.ProgramData("sheet"), "ran"))
	for line := range strings.Lines(string(b)) {
		at, _ := time.Parse(time.RFC3339, strings.TrimSpace(line))
		times = append(times, at.Local().Format("15"))
	}
	return times
}

func (c *onTheClock) gaps() (times []string) {
	c.t.Helper()
	for _, g := range ok(asked(c.a).Gaps("sheet", time.Now()))(c.t) {
		times = append(times, g.At.Local().Format("15"))
	}
	return times
}

func (c *onTheClock) has(ran, gaps string) {
	c.t.Helper()
	if got := strings.Join(c.ran(), " "); got != ran {
		c.t.Fatalf("it ran for %q, want %q", got, ran)
	}
	if got := strings.Join(c.gaps(), " "); got != gaps {
		c.t.Fatalf("its gaps are %q, want %q", got, gaps)
	}
}

func hoursAgo(n int) time.Time {
	return time.Now().Truncate(time.Hour).Add(time.Duration(-n) * time.Hour)
}

func hours(ago ...int) string {
	var out []string
	for _, n := range ago {
		out = append(out, hoursAgo(n).Local().Format("15"))
	}
	return strings.Join(out, " ")
}

const hourly = "schedule: \"0 * * * *\"\nstaleness: 100h\n"

func TestATimeHandedOverBeforeTheDaemonDiesRunsOnceItsBack(t *testing.T) {
	c := runsHourly(t, hourly)
	c.at(hoursAgo(5).Add(-time.Minute))
	c.p.stop()
	c.a.graph.automation("sheet").isAsOf(c.a, hoursAgo(3).Add(time.Minute))
	waits := c.a.graph.automation("sheet").waits()
	if len(waits) == 0 {
		t.Fatal("none of its times came")
	}
	c.dies()
	c.goes()
	c.at(hoursAgo(3).Add(2 * time.Minute))
	c.p.a.graph.Going.Wait()
	c.has(hours(3), hours(5, 4))
	must(t, c.p.a.graph.inside().Does(c.a.graph.automation("sheet").takesIn(waits[len(waits)-1], false, nil)))
	c.p.a.graph.Going.Wait()
	c.at(hoursAgo(3).Add(3 * time.Minute))
	c.dies()
	c.at(hoursAgo(3).Add(4 * time.Minute))
	c.p.a.graph.Going.Wait()
	c.has(hours(3), hours(5, 4))
}

func TestTimesThatComeWhileItRunsAreOneRunAndGaps(t *testing.T) {
	c := runsHourly(t, hourly)
	c.at(hoursAgo(5).Add(-time.Minute))
	c.at(hoursAgo(5).Add(time.Minute))
	waitUntil(t, "the first run", func() bool { return len(c.ran()) == 1 })
	for _, now := range []time.Time{hoursAgo(5).Add(2 * time.Minute), hoursAgo(4).Add(time.Minute), hoursAgo(4).Add(2 * time.Minute), hoursAgo(3).Add(time.Minute), hoursAgo(3).Add(2 * time.Minute)} {
		c.at(now)
	}
	c.goes()
	c.p.a.graph.Going.Wait()
	c.at(hoursAgo(3).Add(3 * time.Minute))
	c.p.a.graph.Going.Wait()
	c.has(hours(5, 3), hours(4))
}

func TestARunThatOutlastsManyOfItsTimesIsFollowedByTheLatest(t *testing.T) {
	c := runsHourly(t, hourly)
	c.at(hoursAgo(60).Add(-time.Minute))
	c.at(hoursAgo(60).Add(time.Minute))
	waitUntil(t, "the first run", func() bool { return len(c.ran()) == 1 })
	for ago := 59; ago > 0; ago-- {
		c.at(hoursAgo(ago).Add(time.Minute))
	}
	waitUntil(t, "the latest waiting behind it", func() bool { return c.a.graph.automation("sheet").hasAJobFor(hoursAgo(1)) })
	c.goes()
	waitUntil(t, "the latest", func() bool { return len(c.ran()) == 2 && !c.a.graph.runsOrWillRun("sheet") })
	if got := strings.Join(c.ran(), " "); got != hours(60, 1) || len(c.gaps()) != 58 {
		t.Fatalf("it ran for %q, with %d gaps", got, len(c.gaps()))
	}
}

func TestWhatWaitedWhenTheDaemonDiedRunsOnceItsBack(t *testing.T) {
	c := runsHourly(t, hourly)
	c.at(hoursAgo(5).Add(-time.Minute))
	c.at(hoursAgo(5).Add(time.Minute))
	waitUntil(t, "the first run", func() bool { return len(c.ran()) == 1 })
	c.at(hoursAgo(4).Add(time.Minute))
	c.at(hoursAgo(3).Add(time.Minute))
	c.dies()
	c.goes()
	c.at(hoursAgo(3).Add(2 * time.Minute))
	c.p.a.graph.Going.Wait()
	if ran := c.ran(); !slices.Equal(ran, strings.Fields(hours(5, 3))) {
		t.Fatalf("it ran for %q", ran)
	}
}

func TestPausedWhileATimeWaitsItRunsItAndNoneThatCameWhilePaused(t *testing.T) {
	for _, ticksWhilePaused := range []bool{false, true} {
		c := runsHourly(t, hourly)
		c.at(hoursAgo(5).Add(-time.Minute))
		c.at(hoursAgo(5).Add(time.Minute))
		waitUntil(t, "the first run", func() bool { return len(c.ran()) == 1 })
		c.at(hoursAgo(3).Add(time.Minute))
		waitUntil(t, "the next one waiting", func() bool { return c.a.graph.automation("sheet").hasAJobFor(hoursAgo(3)) })
		setEnabled(t, c.a, "sheet", false)
		if ticksWhilePaused {
			c.at(hoursAgo(3).Add(2 * time.Minute))
		}
		c.goes()
		c.p.a.graph.Going.Wait()
		setEnabled(t, c.a, "sheet", true)
		c.a.graph.automation("sheet").isOnSinceTheLastTick(t, c.a)
		c.at(hoursAgo(3).Add(3 * time.Minute))
		c.at(hoursAgo(2).Add(time.Minute))
		c.p.a.graph.Going.Wait()
		c.at(hoursAgo(2).Add(2 * time.Minute))
		c.p.a.graph.Going.Wait()
		if ran := c.ran(); !slices.Equal(ran, strings.Fields(hours(5, 3, 2))) {
			t.Fatalf("ticking while paused %v, it ran for %q", ticksWhilePaused, ran)
		}
	}
}

func TestAnotherScheduleWhileATimeWaitsLeavesTheNextTimesToIt(t *testing.T) {
	c := runsHourly(t, hourly)
	c.at(hoursAgo(5).Add(-time.Minute))
	c.at(hoursAgo(5).Add(time.Minute))
	waitUntil(t, "the first run", func() bool { return len(c.ran()) == 1 })
	c.at(hoursAgo(4).Add(time.Minute))
	_ = ok(asked(c.a).SetSetting("automations.sheet.schedule", "30 * * * *"))(t)
	c.a.graph.automation("sheet").isOnSinceTheLastTick(t, c.a)
	c.at(hoursAgo(4).Add(2 * time.Minute))
	c.goes()
	c.p.a.graph.Going.Wait()
	c.at(hoursAgo(4).Add(31 * time.Minute))
	c.p.a.graph.Going.Wait()
	c.at(hoursAgo(4).Add(32 * time.Minute))
	c.dies()
	c.at(hoursAgo(4).Add(33 * time.Minute))
	c.p.a.graph.Going.Wait()
	if ran := timesOf(t, c.a, "sheet"); len(ran) != 3 || !strings.HasPrefix(ran[1], hours(4)+":00") || !strings.HasPrefix(ran[2], hours(4)+":30") {
		t.Fatalf("it ran %q", ran)
	}
}

func TestATimeThatGoesStaleIsOneGapAcrossARestart(t *testing.T) {
	c := runsHourly(t, "schedule: \"0 * * * *\"\nstaleness: 1m\n")
	c.at(hoursAgo(5).Add(-time.Minute))
	for _, ago := range []int{5, 3} {
		c.at(hoursAgo(ago).Add(5 * time.Minute))
		c.p.a.graph.Going.Wait()
		c.dies()
		c.at(hoursAgo(ago).Add(6 * time.Minute))
		c.p.a.graph.Going.Wait()
	}
	c.has("", hours(5, 4, 3))
	if runs := timesOf(t, c.a, "sheet"); len(runs) != 3 {
		t.Fatalf("recorded %q", runs)
	}
}

func TestAWindowMissedAsTheDaemonDiesIsToldOnce(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "true\n")
	addOnEvents(t, a, "check", "program.yaml", recordingHook+"staleness: 100h\nexpect: {schedule: \"0 * * * *\", grace: 10m}\n", "cat >> got.jsonl\n")
	tick := ticksOf(t, a)
	now := hoursAgo(5).Add(-time.Minute)
	through := func(until time.Time) {
		for ; now.Before(until); now = now.Add(occurrence.TickEvery) {
			tick(now)
		}
	}
	through(hoursAgo(5).Add(5 * time.Minute))
	through(hoursAgo(5).Add(12 * time.Minute))
	if got := gotEvents(a, "check"); len(got) != 1 {
		t.Fatalf("told %q", got)
	}
	through(hoursAgo(5).Add(14 * time.Minute))
	if got := gotEvents(a, "check"); len(got) != 1 {
		t.Fatalf("told again: %q", got)
	}
}

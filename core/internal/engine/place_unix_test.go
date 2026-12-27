//go:build unix

package engine

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type onTheClock struct {
	t    *testing.T
	a    *App
	p    *pipeline
	tick func(time.Time)
	last time.Time
}

func runsHourly(t *testing.T, front string) *onTheClock {
	t.Helper()
	a := testApp(t)
	addOnEvents(t, a, "sheet", "program.yaml", "executable: ./act\nwrites: false\neach-run: stands-alone\n"+front, "echo \"$PA_FOR\" >> ran\n"+untilExists("go"))
	setEnabled(t, a, "sheet", true)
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
	c.a = c.a.reloaded(c.t)
	c.starts()
}

func (c *onTheClock) at(now time.Time) {
	c.t.Helper()
	c.tick(now)
	waitUntil(c.t, "its place noted", func() bool { return !c.p.disp.Busy("keep the place of automation sheet on the clock") })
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
	due := c.a.graph.automation("sheet").comesDue([]occurrence.Observed{{Type: occurrence.Ticked, Stream: theClock, Data: occurrence.Tick{Since: hoursAgo(5).Add(-time.Minute), At: hoursAgo(3).Add(time.Minute)}.Data()}})
	if len(due) != 1 {
		t.Fatalf("handed over %v", due)
	}
	c.dies()
	c.goes()
	c.at(hoursAgo(3).Add(2 * time.Minute))
	c.p.disp.Wait()
	c.has(hours(3), hours(5, 4))
	c.p.disp.Take(dispatch.Job{Why: due[0]})
	c.p.disp.Wait()
	c.at(hoursAgo(3).Add(3 * time.Minute))
	c.dies()
	c.at(hoursAgo(3).Add(4 * time.Minute))
	c.p.disp.Wait()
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
	c.p.disp.Wait()
	c.at(hoursAgo(3).Add(3 * time.Minute))
	c.p.disp.Wait()
	c.has(hours(5, 3), hours(4))
}

func TestWhatWaitedWhenTheDaemonDiedRunsOnceItsBack(t *testing.T) {
	c := runsHourly(t, hourly)
	c.at(hoursAgo(5).Add(-time.Minute))
	c.at(hoursAgo(5).Add(time.Minute))
	waitUntil(t, "the first run", func() bool { return len(c.ran()) == 1 })
	c.at(hoursAgo(4).Add(time.Minute))
	c.at(hoursAgo(3).Add(time.Minute))
	c.p.disp.Drop("sheet")
	c.dies()
	c.goes()
	c.at(hoursAgo(3).Add(2 * time.Minute))
	c.p.disp.Wait()
	if ran := c.ran(); !slices.Equal(ran, strings.Fields(hours(5, 3))) {
		t.Fatalf("it ran for %q", ran)
	}
}

func TestPausedWhileATimeWaitsItDoesntRunItOnceResumed(t *testing.T) {
	for _, ticksWhilePaused := range []bool{false, true} {
		c := runsHourly(t, hourly)
		c.at(hoursAgo(5).Add(-time.Minute))
		c.at(hoursAgo(5).Add(time.Minute))
		waitUntil(t, "the first run", func() bool { return len(c.ran()) == 1 })
		c.at(hoursAgo(3).Add(time.Minute))
		setEnabled(t, c.a, "sheet", false)
		if ticksWhilePaused {
			c.at(hoursAgo(3).Add(2 * time.Minute))
		}
		c.goes()
		c.p.disp.Wait()
		setEnabled(t, c.a, "sheet", true)
		c.at(hoursAgo(3).Add(3 * time.Minute))
		c.at(hoursAgo(2).Add(time.Minute))
		c.p.disp.Wait()
		c.at(hoursAgo(2).Add(2 * time.Minute))
		c.p.disp.Wait()
		if ran := c.ran(); !slices.Equal(ran, strings.Fields(hours(5, 2))) {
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
	c.at(hoursAgo(4).Add(2 * time.Minute))
	c.goes()
	c.p.disp.Wait()
	c.at(hoursAgo(4).Add(31 * time.Minute))
	c.p.disp.Wait()
	c.at(hoursAgo(4).Add(32 * time.Minute))
	c.dies()
	c.at(hoursAgo(4).Add(33 * time.Minute))
	c.p.disp.Wait()
	if ran := timesOf(t, c.a, "sheet"); len(ran) != 3 || !strings.HasPrefix(ran[1], hours(4)+":00") || !strings.HasPrefix(ran[2], hours(4)+":30") {
		t.Fatalf("it ran %q", ran)
	}
}

func TestATimeThatGoesStaleIsOneGapAcrossARestart(t *testing.T) {
	c := runsHourly(t, "schedule: \"0 * * * *\"\nstaleness: 1m\n")
	c.at(hoursAgo(5).Add(-time.Minute))
	for _, ago := range []int{5, 3} {
		c.at(hoursAgo(ago).Add(5 * time.Minute))
		c.p.disp.Wait()
		c.dies()
		c.at(hoursAgo(ago).Add(6 * time.Minute))
		c.p.disp.Wait()
	}
	c.has("", hours(5, 4, 3))
	if runs := timesOf(t, c.a, "sheet"); len(runs) != 2 {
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
	place := a.graph.automation("check").place()
	through(hoursAgo(5).Add(12 * time.Minute))
	if got := gotEvents(a, "check"); len(got) != 1 {
		t.Fatalf("told %q", got)
	}
	a.graph.automation("check").moveTo(place)
	through(hoursAgo(5).Add(14 * time.Minute))
	if got := gotEvents(a, "check"); len(got) != 1 {
		t.Fatalf("told again: %q", got)
	}
	if now := a.graph.automation("check").place(); now.Expected.Equal(*place.Expected) {
		t.Fatal("its place isn't noted again")
	}
}

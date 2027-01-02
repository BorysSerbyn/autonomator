//go:build unix

package engine

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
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
	dead.state.Between(func() { dead.theApp().exists.Becomes(map[string]statustree.Node{theAppsKey: dead.theApp()}) })
	c.starts()
}

func (c *onTheClock) at(now time.Time) {
	c.t.Helper()
	c.tick(now)
	waitUntil(c.t, "its place noted", func() bool {
		return !c.p.sequencer.Busy("read the time") && !c.p.sequencer.Busy("keep the place of automation sheet on the clock")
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

func TestAPlaceNotedBeforeOrAfterTheTimeIsReadKeepsWhatCameDue(t *testing.T) {
	for what, readsTheTime := range map[string]func(c *onTheClock, at time.Time, notes func()){
		"before": func(c *onTheClock, at time.Time, notes func()) {
			notes()
			if err := ranNamed(c.a, "keep the place of automation sheet as it's turned off or edited"); err != nil {
				c.t.Fatal(err)
			}
			c.reads(at)
		},
		"after": func(c *onTheClock, at time.Time, notes func()) {
			c.reads(at)
			c.p.sequencer.Going.Wait()
			notes()
		},
	} {
		t.Run(what, func(t *testing.T) {
			c := runsHourly(t, hourly)
			c.goes()
			c.at(hoursAgo(1).Add(-time.Minute))
			c.p.sequencer.Going.Wait()
			due := hoursAgo(1).Add(time.Minute)
			readsTheTime(c, due, func() { c.a.graph.automation("sheet").isAsOf(c.a, due) })
			waitUntil(t, "it to run", func() bool { return len(c.ran()) == 1 })
			c.has(hours(1), "")
		})
	}
}

func (c *onTheClock) reads(at time.Time) {
	c.t.Helper()
	clock := c.a.graph.clock()
	if err := c.a.change(&changeOf[*clockStream]{clock, func(n *clockStream) error { return n.ticked.holds(timeRead{at: at, hadItsTurn: at}) }}); err != nil {
		c.t.Fatal(err)
	}
}

func TestATimeHandedOverBeforeTheDaemonDiesRunsOnceItsBack(t *testing.T) {
	c := runsHourly(t, hourly)
	c.at(hoursAgo(5).Add(-time.Minute))
	c.p.stop()
	c.a.graph.automation("sheet").isAsOf(c.a, hoursAgo(3).Add(time.Minute))
	waits := c.a.graph.automation("sheet").waits()
	if len(waits) != 1 {
		t.Fatalf("it took in %+v", waits)
	}
	c.dies()
	c.goes()
	c.at(hoursAgo(3).Add(2 * time.Minute))
	c.p.sequencer.Going.Wait()
	c.has(hours(3), hours(5, 4))
	_ = c.p.disp.Take(t.Context(), *c.a.graph.automation("sheet").jobFor(waits[0], nil))
	c.p.sequencer.Going.Wait()
	c.at(hoursAgo(3).Add(3 * time.Minute))
	c.dies()
	c.at(hoursAgo(3).Add(4 * time.Minute))
	c.p.sequencer.Going.Wait()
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
	c.p.sequencer.Going.Wait()
	c.at(hoursAgo(3).Add(3 * time.Minute))
	c.p.sequencer.Going.Wait()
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
	c.p.sequencer.Going.Wait()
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
		c.p.sequencer.Going.Wait()
		setEnabled(t, c.a, "sheet", true)
		c.at(hoursAgo(3).Add(3 * time.Minute))
		c.at(hoursAgo(2).Add(time.Minute))
		c.p.sequencer.Going.Wait()
		c.at(hoursAgo(2).Add(2 * time.Minute))
		c.p.sequencer.Going.Wait()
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
	c.p.sequencer.Going.Wait()
	c.at(hoursAgo(4).Add(31 * time.Minute))
	c.p.sequencer.Going.Wait()
	c.at(hoursAgo(4).Add(32 * time.Minute))
	c.dies()
	c.at(hoursAgo(4).Add(33 * time.Minute))
	c.p.sequencer.Going.Wait()
	if ran := timesOf(t, c.a, "sheet"); len(ran) != 3 || !strings.HasPrefix(ran[1], hours(4)+":00") || !strings.HasPrefix(ran[2], hours(4)+":30") {
		t.Fatalf("it ran %q", ran)
	}
}

func TestATimeThatGoesStaleIsOneGapAcrossARestart(t *testing.T) {
	c := runsHourly(t, "schedule: \"0 * * * *\"\nstaleness: 1m\n")
	c.at(hoursAgo(5).Add(-time.Minute))
	for _, ago := range []int{5, 3} {
		c.at(hoursAgo(ago).Add(5 * time.Minute))
		c.p.sequencer.Going.Wait()
		c.dies()
		c.at(hoursAgo(ago).Add(6 * time.Minute))
		c.p.sequencer.Going.Wait()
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
	place := a.graph.automation("check").isAt()
	through(hoursAgo(5).Add(12 * time.Minute))
	if got := gotEvents(a, "check"); len(got) != 1 {
		t.Fatalf("told %q", got)
	}
	a.graph.automation("check").isNowAt(&place)
	through(hoursAgo(5).Add(14 * time.Minute))
	if got := gotEvents(a, "check"); len(got) != 1 {
		t.Fatalf("told again: %q", got)
	}
	if now := a.graph.automation("check").isAt(); now.Expected.Equal(*place.Expected) {
		t.Fatal("its place isn't noted again")
	}
}

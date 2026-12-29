//go:build unix

package engine

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func copyOfTheData(t *testing.T, a *App) *App {
	t.Helper()
	to := t.TempDir()
	err := filepath.WalkDir(a.Layout.Data(), func(path string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		rel, _ := filepath.Rel(a.Layout.Data(), path)
		switch {
		case err != nil:
			return err
		case d.IsDir():
			return os.MkdirAll(filepath.Join(to, rel), 0o700)
		case !d.Type().IsRegular():
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		return os.WriteFile(filepath.Join(to, rel), b, info.Mode())
	})
	if err != nil {
		t.Error(err)
	}
	return NewApp(LayoutOf(filepath.Join(to, filepath.Base(a.Layout.Config()))), a.Plugins.Secrets)
}

func TestWhereverTheDaemonDiesATimeRunsOnceAndItsGapStays(t *testing.T) {
	due := hoursAgo(3)
	catchesUp := func(t *testing.T, a *App) {
		pipelineOf(t, a)
		if err := a.change(&catchUpRequested{Name: "sheet", At: time.Now()}); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, "it caught up", func() bool { return a.graph.automation("sheet").gaps.CatchingUp() == nil })
	}
	comesDue := func(t *testing.T, a *App) {
		tick := ticksOf(t, a)
		tick(due.Add(-time.Minute))
		tick(due.Add(5 * time.Minute))
	}
	for what, c := range map[string]struct {
		body, staleness string
		gaps            int
		goes            func(t *testing.T, a *App)
	}{
		"a catch-up that works": {"true\n", "100h", 1, catchesUp},
		"a catch-up that fails": {"exit 1\n", "100h", 1, catchesUp},
		"a run that works":      {"true\n", "100h", 0, comesDue},
		"a run that fails":      {"exit 1\n", "100h", 0, comesDue},
		"a run too late":        {"true\n", "1m", 0, comesDue},
	} {
		t.Run(what, func(t *testing.T) {
			a := testApp(t)
			addOnEvents(t, a, "sheet", "program.yaml", "executable: ./act\nwrites: false\nschedule: \"0 * * * *\"\nstaleness: "+c.staleness+"\neach-run: stands-alone\n", "echo \"$PA_FOR\" >> ran\n"+c.body)
			setEnabled(t, a, "sheet", true)
			times := []string{occurrence.Key(due)}
			if c.gaps > 0 {
				times = hourlyGaps(t, a, "sheet", c.gaps)
			}
			var copying sync.Mutex
			var left []*App
			n := loaded(a).automation("sheet")
			dies := func() {
				copying.Lock()
				defer copying.Unlock()
				left = append(left, copyOfTheData(t, a))
			}
			n.automator.runs.Tells(dies)
			n.gaps.Tells(dies)
			c.goes(t, a)
			copying.Lock()
			dead := slices.Clone(left)
			copying.Unlock()
			if len(dead) < 2 {
				t.Fatalf("it wrote only %d times", len(dead))
			}
			for i, b := range dead {
				t.Run("at write "+strconv.Itoa(i+1), func(t *testing.T) {
					startDaemon(t, b, "sheet")
					n := b.graph.automation("sheet")
					waitUntil(t, "nothing left to do", func() bool {
						return n.gaps.CatchingUp() == nil && !b.graph.disp.Busy("sheet") && !slices.ContainsFunc(n.automator.runs.Kept(), func(e history.Entry) bool { return stillOpen(e.Run) })
					})
					ran := map[string]int{}
					written, _ := os.ReadFile(filepath.Join(b.Layout.ProgramData("sheet"), "ran"))
					for _, line := range strings.Fields(string(written)) {
						ran[occurrence.Key(ok(time.Parse(time.RFC3339, line))(t))]++
					}
					runs := ok(history.List(b.Layout.History(), history.Filter{Hook: "sheet"}))(t)
					for _, at := range times {
						worked := slices.ContainsFunc(runs, func(r history.Summary) bool { return r.Occurrence == at && r.Outcome == runstatus.OutcomeSuccess })
						open := slices.ContainsFunc(n.gaps.Shown(), func(g runstatus.Gap) bool { return g.Occurrence == at })
						if ran[at] > 1 || worked == open {
							t.Errorf("%s ran %d times; it worked: %v, it's a gap: %v", at, ran[at], worked, open)
						}
					}
				})
			}
		})
	}
}

func inHistory(a *App, outcome runstatus.Outcome) func() bool {
	return func() bool {
		return slices.ContainsFunc(a.graph.automation("acts").automator.runs.Kept(), func(e history.Entry) bool { return e.Outcome == outcome })
	}
}

func TestWhatHadYetToBeginAsTheDaemonStoppedBeginsAtTheNextStart(t *testing.T) {
	comes := map[string]struct {
		trigger string
		comes   func(t *testing.T, p *pipeline)
	}{
		"an event": {"on: {stream: cal, type: meeting.started}\n", func(_ *testing.T, p *pipeline) {
			p.prints("cal", []occurrence.Observed{{ID: "1", Type: "meeting.started", At: hoursAgo(3)}})
		}},
		"a time": {"schedule: \"0 * * * *\"\n", func(t *testing.T, p *pipeline) {
			tick := ticksOn(t, p)
			due := hoursAgo(0)
			tick(due.Add(-time.Minute))
			waitUntil(t, "its place on the clock", func() bool { return p.a.graph.automation("acts").place().Listening != nil })
			tick(due)
		}},
		"a catch-up": {"schedule: \"0 * * * *\"\n", func(t *testing.T, p *pipeline) {
			missedAt(t, p.a, "acts", hoursAgo(3))
			if err := p.a.change(&catchUpRequested{Name: "acts", At: time.Now()}); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for what, c := range comes {
		for staleness, want := range map[string]runstatus.Outcome{"100h": runstatus.OutcomeSuccess, "1ms": runstatus.OutcomeMissed} {
			if what == "a catch-up" {
				want = runstatus.OutcomeSuccess
			}
			t.Run(what+" with a staleness of "+staleness, func(t *testing.T) {
				a := testApp(t)
				photosApp(t, a)
				addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "sleep 60\n")
				addOnEvents(t, a, "acts", "program.yaml", "executable: ./act\nwrites: false\nneeds: [photos]\neach-run: stands-alone\nstaleness: 100h\n"+c.trigger, "echo ran >> ran\n")
				ctx, stop := context.WithCancel(context.Background())
				p := begun(t, newPipeline(ctx, a))
				if err := a.graph.writer.apply(&appsClaimed{by: newAutomation("backup"), hold: []*ExternalApp{a.graph.externalApp("photos")}}); err != nil {
					t.Fatal(err)
				}
				c.comes(t, p)
				waitUntil(t, "it waiting for its turn", inHistory(a, runstatus.OutcomeQueued))
				changeSetting(t, a, "automations.acts.staleness", staleness)
				stop()
				p.stop()
				a.graph.savedAtStop()

				b := a.reloaded(t)
				startDaemon(t, b, "acts")
				waitUntil(t, "it recorded as "+string(want), inHistory(b, want))
				runs := ok(history.List(b.Layout.History(), history.Filter{Hook: "acts"}))(t)
				ran, _ := os.ReadFile(filepath.Join(b.Layout.ProgramData("acts"), "ran"))
				if len(runs) != 1 || want == runstatus.OutcomeSuccess != (string(ran) == "ran\n") {
					t.Fatalf("it ran %q; recorded %+v", ran, runs)
				}
			})
		}
	}
}

func TestATimeThatPassesWhileItsBlockedIsAGapAndOneWhileItsPausedIsNot(t *testing.T) {
	first, second := hoursAgo(3), hoursAgo(2)
	both := first.Local().Format("15") + " " + second.Local().Format("15")
	for what, c := range map[string]struct {
		eachRun string
		paused  bool
		gaps    string
	}{
		"blocked":                {"stands-alone", false, both},
		"paused":                 {"stands-alone", true, ""},
		"blocked and supersedes": {"supersedes-previous", false, ""},
	} {
		t.Run(what, func(t *testing.T) {
			a := testApp(t)
			writePrompt(t, a, "sheet", "autonomator.servers: [nowhere]\nautonomator.each-run: "+c.eachRun+"\nautonomator.schedule: \"0 * * * *\"\nautonomator.staleness: 100h\n")
			setEnabled(t, a, "sheet", !c.paused)
			tick := ticksOf(t, a)
			tick(first.Add(-time.Minute))
			tick(first.Add(time.Minute))
			tick(second.Add(time.Minute))
			tick(second.Add(2 * time.Minute))
			var gaps []string
			if c.eachRun == "stands-alone" {
				gaps = (&onTheClock{t: t, a: a}).gaps()
			}
			if got := strings.Join(gaps, " "); got != c.gaps {
				t.Fatalf("its gaps are %q, want %q", got, c.gaps)
			}
			if run := lastRunOf(a, "sheet"); run != nil {
				t.Fatalf("it ran: %+v", run)
			}
		})
	}
}

func TestAGapDismissedWhileALaterTimeWaitsStaysDismissedAfterAStop(t *testing.T) {
	passed, waited := hoursAgo(3), hoursAgo(2)
	a := testApp(t)
	photosApp(t, a)
	addOnEvents(t, a, "sheet", "program.yaml", "executable: ./act\nwrites: false\nneeds: [photos]\neach-run: stands-alone\n"+hourly, "true\n")
	setEnabled(t, a, "sheet", true)
	ctx, stop := context.WithCancel(context.Background())
	p := begun(t, newPipeline(ctx, a))
	if err := a.graph.writer.apply(&appsClaimed{by: newAutomation("backup"), hold: []*ExternalApp{a.graph.externalApp("photos")}}); err != nil {
		t.Fatal(err)
	}
	c := &onTheClock{t: t, a: a, p: p, tick: ticksOn(t, p)}
	c.at(passed.Add(-time.Minute))
	c.at(waited.Add(time.Minute))
	waitUntil(t, "the time it passed being a gap", func() bool { return slices.Equal(c.gaps(), []string{passed.Local().Format("15")}) })
	if err := a.change(&dismissedGaps{Name: "sheet", Occurrences: []string{occurrence.Key(passed)}, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	stop()
	p.stop()
	a.graph.savedAtStop()

	c.a = a.reloaded(t)
	c.a.recordInterrupted()
	c.starts()
	c.at(waited.Add(2 * time.Minute))
	c.p.disp.Wait()
	c.has("", "")
	if run := lastRunOf(c.a, "sheet"); run == nil || run.Outcome != runstatus.OutcomeSuccess || run.Occurrence != occurrence.Key(waited) {
		t.Fatalf("the time that waited: %+v", run)
	}
}

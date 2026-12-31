//go:build unix

package engine

import (
	"context"
	"errors"
	"io"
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
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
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
		waitUntil(t, "it caught up", func() bool { return !a.graph.automation("sheet").catchesUp() })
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
			n.history().runs.Tells(dies)
			n.toDo().items.Tells(dies)
			c.goes(t, a)
			copying.Lock()
			dead := slices.Clone(left)
			copying.Unlock()
			if len(dead) < 2 {
				t.Fatalf("it wrote only %d times", len(dead))
			}
			for i, b := range dead {
				t.Run("at write "+strconv.Itoa(i+1), func(t *testing.T) {
					yetToBegin := slices.ContainsFunc(ok(history.List(b.Layout.History(), history.Filter{Hook: "sheet"}))(t), func(r history.Summary) bool { return !r.Began() })
					startDaemon(t, b, "sheet")
					n := b.graph.automation("sheet")
					waitUntil(t, "nothing left to do", func() bool {
						return !n.catchesUp() && !b.graph.runsOrWillRun("sheet") && !slices.ContainsFunc(n.history().runs.Kept(), func(e history.Entry) bool { return !e.Ended() })
					})
					ran := map[string]int{}
					written, _ := os.ReadFile(filepath.Join(b.Layout.ProgramData("sheet"), "ran"))
					for _, line := range strings.Fields(string(written)) {
						ran[occurrence.Key(ok(time.Parse(time.RFC3339, line))(t))]++
					}
					runs := ok(history.List(b.Layout.History(), history.Filter{Hook: "sheet"}))(t)
					for _, at := range times {
						worked := slices.ContainsFunc(runs, func(r history.Summary) bool { return r.Occurrence == at && r.Outcome == runstatus.OutcomeSuccess })
						open := slices.ContainsFunc(n.gapsShown(time.Now()), func(g runstatus.Gap) bool { return g.Occurrence == at })
						if ran[at] > 1 || worked == open || yetToBegin && ran[at] == 0 {
							t.Errorf("%s ran %d times; it worked: %v, it's a gap: %v", at, ran[at], worked, open)
						}
					}
				})
			}
		})
	}
}

func TestWhatWaitedAsTheDaemonStoppedRunsOnceOrIsRecordedWithItsGapWhateverChanged(t *testing.T) {
	due := hoursAgo(1)
	ticks := func(t *testing.T, p *pipeline) {
		tick := ticksOn(t, p)
		tick(due.Add(-time.Minute))
		waitUntil(t, "its place on the clock", func() bool { return p.a.graph.toDo("acts").isAt().Listening != nil })
		tick(due.Add(time.Minute))
	}
	kinds := map[string]struct {
		trigger string
		comes   func(t *testing.T, p *pipeline)
		key     string
	}{
		"an event": {"on: {stream: cal, type: meeting.started}\n", func(_ *testing.T, p *pipeline) {
			p.prints("cal", []occurrence.Observed{{ID: "1", Type: "meeting.started", At: due, Stream: "cal"}})
		}, "cal:1"},
		"a time": {"schedule: \"0 * * * *\"\n", ticks, occurrence.Key(due)},
		"a time behind a run by hand": {"schedule: \"0 * * * *\"\n", func(t *testing.T, p *pipeline) {
			askedToRun(p.a, "acts")
			ticks(t, p)
		}, occurrence.Key(due)},
		"a catch-up": {"schedule: \"0 * * * *\"\n", func(t *testing.T, p *pipeline) {
			missedAt(t, p.a, "acts", due)
			if err := p.a.change(&catchUpRequested{Name: "acts", At: time.Now()}); err != nil {
				t.Fatal(err)
			}
		}, occurrence.Key(due)},
	}
	installed := func(t *testing.T, a *App) string { return ok(a.InstalledAutomation("acts"))(t).Path() }
	for what, c := range map[string]struct {
		only    string
		waiting func(t *testing.T, a *App)
		off     func(t *testing.T, a *App)
		runs    bool
	}{
		"nothing changed": {runs: true},
		"it's too old by then": {only: "an event a time", off: func(t *testing.T, a *App) {
			changeSetting(t, a, "automations.acts.staleness", "1ms")
		}},
		"it was paused": {only: "an event a time", off: func(t *testing.T, a *App) { setEnabled(t, a, "acts", false) }},
		"its program was edited": {off: func(t *testing.T, a *App) {
			writeExe(t, filepath.Dir(installed(t, a)), "act", "echo \"$PA_FOR\" >> ran # edited\n")
		}},
		"its file no longer loads": {only: "an event a time", off: func(t *testing.T, a *App) {
			writeFile(t, installed(t, a), "executable: [")
		}},
		"its file is gone": {only: "an event a time", off: func(t *testing.T, a *App) {
			if err := os.Remove(installed(t, a)); err != nil {
				t.Fatal(err)
			}
		}},
		"what it ran since can't be read": {only: "an event a time", off: func(t *testing.T, a *App) {
			writeFile(t, filepath.Join(a.Layout.History(), "acts", time.Now().UTC().Format("2006-01-02T150405Z")+".json"), "{")
		}},
		"it has another schedule": {only: "a time", off: func(t *testing.T, a *App) {
			changeSetting(t, a, "automations.acts.schedule", "59 23 31 12 *")
		}, runs: true},
		"its old runs were pruned": {only: "an event a time", waiting: func(t *testing.T, a *App) {
			old := time.Now().AddDate(-1, 0, 0)
			recordRun(a, occurrence.At("acts", occurrence.Manual, old), runstatus.Run{StartedAt: old, FinishedAt: &old, Outcome: runstatus.OutcomeSuccess})
			if err := decidedNow(a, a.graph.automation("acts").history(), a.graph.automation("acts").history().prune); err != nil {
				t.Fatal(err)
			}
		}, runs: true},
		"a later time was missed": {only: "a time", waiting: func(_ *testing.T, a *App) {
			recordMissed(a, occurrence.At("acts", occurrence.OnEvent, due.Add(time.Hour)), droppedRun(nil, "too late"))
		}, runs: true},
	} {
		for kind, k := range kinds {
			if c.only != "" && !strings.Contains(c.only, strings.TrimSuffix(kind, " behind a run by hand")) {
				continue
			}
			t.Run(kind+", and "+what, func(t *testing.T) {
				a := testApp(t)
				photosApp(t, a)
				addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "sleep 60\n")
				addOnEvents(t, a, "acts", "program.yaml", "executable: ./act\nwrites: false\nneeds: [photos]\neach-run: stands-alone\nstaleness: 100h\n"+k.trigger, "echo \"$PA_FOR\" >> ran\n")
				ctx, stop := context.WithCancel(context.Background())
				t.Cleanup(stop)
				p := begun(t, newPipeline(ctx, a))
				if err := a.graph.writer.apply(&appsClaimed{by: newAutomation("backup"), hold: []*ExternalApp{a.graph.externalApp("photos")}}); err != nil {
					t.Fatal(err)
				}
				k.comes(t, p)
				waitUntil(t, "it waiting for its turn", func() bool {
					return has(a.graph.automation("acts"), runstatus.OutcomeQueued)
				})
				waitUntil(t, "it being on the list", func() bool {
					return len(a.graph.toDo("acts").items.Waiting()) == 1 || a.graph.automation("acts").catchesUp()
				})
				if c.waiting != nil {
					c.waiting(t, a)
				}
				stop()
				p.stop()
				a.graph.savedAtStop()
				if c.off != nil {
					off := a.reloaded(t)
					c.off(t, off)
					off.graph.savedAtStop()
				}

				b := a.reloaded(t)
				turnedAway := kind == "a catch-up" && !c.runs
				daemonUntil(t, b, "it recorded once, or its catch-up over", func() bool {
					var its []history.Summary
					for _, r := range ok(history.List(b.Layout.History(), history.Filter{Hook: "acts"}))(t) {
						if r.Occurrence == k.key {
							its = append(its, r)
						}
					}
					if turnedAway {
						return len(its) == 1 && its[0].Outcome == runstatus.OutcomeMissed && statusHook(b, "acts") != nil
					}
					lines := 1
					if kind == "a catch-up" {
						lines = 2
					}
					return len(its) == lines && its[0].Ended() && (its[0].Outcome == runstatus.OutcomeSuccess) == c.runs
				})
				written, _ := os.ReadFile(filepath.Join(b.Layout.ProgramData("acts"), "ran"))
				var gaps history.Gaps
				ran, _ := ok(b.runsOf("acts"))(t).From(due.Add(-time.Hour))
				for _, e := range ran {
					gaps = gaps.After(&e)
				}
				gap := slices.ContainsFunc(gaps.Open(), func(g history.Gap) bool { return g.Key() == k.key })
				times := 0
				if c.runs {
					times = 1
				}
				if got := strings.Count(string(written), due.Format(time.RFC3339)); got != times || gap == c.runs {
					t.Fatalf("it ran %d times (%q); it's a gap: %v", got, written, gap)
				}
			})
		}
	}
}

func TestARunWhoseTurnComesAsTheDaemonStopsDoesntBegin(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "acts", "program.yaml", "executable: ./act\nwrites: false\n"+hourly, "echo ran >> ran\n")
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if err := a.graph.automation("acts").runFor(occurrence.At("acts", occurrence.OnEvent, hoursAgo(0)), nil).run(ctx); !errors.Is(err, errNextStart) || lastRunOf(a, "acts") != nil {
		t.Fatalf("%v, recorded as %+v", err, lastRunOf(a, "acts"))
	}
}

func TestATimeStopsWaitingOnlyOnceALaterOneReplacesIt(t *testing.T) {
	c := runsHourly(t, hourly)
	n := c.a.graph.automation("sheet")
	waiting := func() string {
		var times []string
		for _, r := range n.toDo().items.Waiting() {
			times = append(times, r.Time.Local().Format("15"))
		}
		return strings.Join(times, " ")
	}
	c.at(hoursAgo(5).Add(-time.Minute))
	c.at(hoursAgo(5).Add(time.Minute))
	waitUntil(t, "the first run", func() bool { return len(c.ran()) == 1 })
	c.at(hoursAgo(4).Add(time.Minute))
	if got := waiting(); got != hours(5, 4) || len(c.gaps()) != 0 {
		t.Fatalf("while the first runs, %q wait, and its gaps are %v", got, c.gaps())
	}
	c.at(hoursAgo(3).Add(time.Minute))
	if got := waiting(); got != hours(5, 3) || !slices.Equal(c.gaps(), []string{hours(4)}) {
		t.Fatalf("once a later one replaced it, %q wait, and its gaps are %v", got, c.gaps())
	}
	c.goes()
	c.p.loop.Going.Wait()
}

func TestATimeThatComesAsTheDaemonStopsWaitsOnRecord(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "acts", "program.yaml", "executable: ./act\nwrites: false\n"+hourly, "true\n")
	ctx, stop := context.WithCancel(context.Background())
	stop()
	n := a.graph.automation("acts")
	waitsInLine(a, occurrence.At("acts", occurrence.OnEvent, hoursAgo(0))).Work.Does(ctx)
	if waits := n.toDo().items.Waiting(); len(n.itsJobs()) > 0 || len(waits) != 1 || !waits[0].Time.Equal(hoursAgo(0)) {
		t.Fatalf("it ran as %+v, on record: %+v", n.itsJobs(), waits)
	}
}

func TestARunStillGoingIsntPruned(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "backup", "")
	changeSetting(t, a, "history.max-runs", "100")
	began := time.Now()
	nowGoes(t, a, "backup", runstatus.Run{StartedAt: began, Outcome: runstatus.OutcomeRunning, Deadline: new(began.Add(time.Hour))})
	for i := range 101 {
		at := began.Add(time.Duration(i+1) * time.Second)
		recordRun(a, occurrence.At("backup", occurrence.Manual, at), runstatus.Run{StartedAt: at, FinishedAt: &at, Outcome: runstatus.OutcomeSuccess})
	}
	if err := decidedNow(a, a.graph.automation("backup").history(), a.graph.automation("backup").history().prune); err != nil {
		t.Fatal(err)
	}
	runs := ok(history.List(a.Layout.History(), history.Filter{Hook: "backup"}))(t)
	if len(runs) != 101 || !slices.ContainsFunc(runs, func(r history.Summary) bool { return !r.Ended() }) {
		t.Fatalf("%d left", len(runs))
	}
}

func TestAGapDismissedWhileALaterTimeWaitsStaysDismissedAfterAStop(t *testing.T) {
	passed, waited := hoursAgo(1), hoursAgo(0)
	a := testApp(t)
	photosApp(t, a)
	addOnEvents(t, a, "sheet", "program.yaml", "executable: ./act\nwrites: false\nneeds: [photos]\neach-run: stands-alone\n"+hourly, "true\n")
	ctx, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	p := begun(t, newPipeline(ctx, a))
	if err := a.graph.writer.apply(&appsClaimed{by: newAutomation("backup"), hold: []*ExternalApp{a.graph.externalApp("photos")}}); err != nil {
		t.Fatal(err)
	}
	c := &onTheClock{t: t, a: a, p: p, tick: ticksOn(t, p)}
	c.at(passed.Add(-time.Minute))
	c.at(waited.Add(time.Second))
	waitUntil(t, "the time it passed being a gap", func() bool { return slices.Equal(c.gaps(), []string{passed.Local().Format("15")}) })
	if err := a.change(&dismissedGaps{Name: "sheet", Occurrences: []string{occurrence.Key(passed)}, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	stop()
	p.stop()
	a.graph.savedAtStop()

	b := a.reloaded(t)
	daemonUntil(t, b, "the time that waited run", func() bool {
		runs := ok(history.List(b.Layout.History(), history.Filter{Hook: "sheet"}))(t)
		return len(runs) == 2 && runs[0].Outcome == runstatus.OutcomeSuccess && runs[0].Occurrence == occurrence.Key(waited)
	})
	if gaps := ok(asked(b).Gaps("sheet", time.Now()))(t); len(gaps) != 0 {
		t.Fatalf("its gaps: %+v", gaps)
	}
}

func daemonUntil(t *testing.T, a *App, what string, so func() bool) {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	stopped := make(chan error, 1)
	go func() { stopped <- a.Daemon(ctx, nil) }()
	defer func() {
		stop()
		if err := <-stopped; err != nil {
			t.Error(err)
		}
	}()
	waitUntil(t, what, so)
}

func TestATimeThatPassesWhileWhatItNeedsIsRedIsAGapOnlyIfEachRunCountsAndNoneWhileItsPaused(t *testing.T) {
	first, second := hoursAgo(3), hoursAgo(2)
	both := first.Local().Format("15") + " " + second.Local().Format("15")
	for what, c := range map[string]struct {
		eachRun string
		paused  bool
		gaps    string
	}{
		"red below":                {"stands-alone", false, both},
		"paused":                   {"stands-alone", true, ""},
		"red below and supersedes": {"supersedes-previous", false, ""},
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
			if run := lastRunOf(a, "sheet"); (run != nil || !a.graph.toDo("sheet").items.Empty()) && c.gaps == "" {
				t.Fatalf("it's recorded as %+v", run)
			}
		})
	}
}

type lockedKeyring struct {
	secrets.Store
	unlocked context.Context
	isAsked  func()
}

func (k lockedKeyring) Get(string) (string, error) {
	k.isAsked()
	<-k.unlocked.Done()
	return "", secrets.ErrLocked
}

func TestAnEventIsActedOnThoughTheKeyringNeverAnswersAsTheDaemonStarts(t *testing.T) {
	a := testApp(t)
	addProvider(t, a, "mine", map[string]string{"url": "https://api.anthropic.com"})
	addStream(t, a, "news", "executable: ./watch\nmode: live\n", "echo '{\"id\":\"1\",\"type\":\"came\"}'\nexec sleep 100\n")
	addOnEvents(t, a, "reads", "automation.yaml", "executable: ./act\nwrites: false\non: {stream: news, type: came}\n", "cat > /dev/null\n")
	asked, isAsked := context.WithCancel(t.Context())
	unlocked, unlocks := context.WithTimeout(t.Context(), 15*time.Second)
	defer unlocks()
	b := a.reloaded(t)
	b.Plugins.Secrets = lockedKeyring{b.Plugins.Secrets, unlocked, isAsked}
	daemonUntil(t, b, "the event acted on", func() bool {
		runs := ok(history.List(b.Layout.History(), history.Filter{Hook: "reads"}))(t)
		acted := asked.Err() != nil && len(runs) == 1 && runs[0].Outcome == runstatus.OutcomeSuccess
		if acted {
			unlocks()
		}
		return acted
	})
}

func TestALineSaysWhetherEachRunCountedAsItWasQueuedAndWhichCatchUpItWasFor(t *testing.T) {
	a := testApp(t)
	front := "executable: ./act\nwrites: false\nschedule: \"0 * * * *\"\nstaleness: 100h\n"
	addOnEvents(t, a, "sheet", "program.yaml", front+"each-run: stands-alone\n", untilExists("go"))
	hourlyGaps(t, a, "sheet", 1)
	setEnabled(t, a, "sheet", true)
	p, n, asked := pipelineOf(t, a), a.graph.automation("sheet"), time.Now()
	must(t, a.change(&catchUpRequested{Name: "sheet", At: asked}))
	waitUntil(t, "it runs", func() bool { return has(n, runstatus.OutcomeRunning) })
	byHand := newRunAsk(t.Context(), occurrence.At("sheet", occurrence.Manual, time.Now()), false, "", io.Discard)
	_ = p.disp.Take(t.Context(), *n.jobFor(byHand.occ, byHand))
	changeSetting(t, a, "automations.sheet.each-run", settings.EachRunSupersedes)
	writeFile(t, filepath.Join(a.Layout.ProgramData("sheet"), "go"), "")
	_, err := byHand.wait(t.Context())
	must(t, err)
	kept := n.history().runs.Kept()
	caughtUp, manual := kept[len(kept)-2], kept[len(kept)-1]
	if !caughtUp.StandsAlone || caughtUp.AskedAt == nil || !caughtUp.AskedAt.Equal(asked) {
		t.Errorf("the catch-up's line: %+v", caughtUp)
	}
	if !manual.StandsAlone || manual.AskedAt != nil {
		t.Errorf("the line of a run by hand, queued while each run counted: %+v", manual)
	}
}

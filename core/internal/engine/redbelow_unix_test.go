//go:build unix

package engine

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/datasets"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func (w listening) comesDue(name string, at time.Time) error { return w.due(name, at)() }

func (w listening) due(name string, at time.Time) (goes func() error) {
	n := w.a.graph.automation(name)
	why := occurrence.At(name, occurrence.OnEvent, at)
	if def := n.runnable(); def.On != nil {
		why = occurrence.Of(name, occurrence.OnEvent, event(at.Format(time.RFC3339Nano), def.On.Type, at))
	}
	j := waitsInLine(w.a, why)
	return func() error { return w.goes(n, j.Why) }
}

func (w listening) goes(n *automation, why occurrence.Actual) error {
	ctx, cancel := context.WithTimeout(w.t.Context(), 20*time.Second)
	defer cancel()
	ask := newRunAsk(w.t.Context(), why, false, "", io.Discard)
	_ = w.a.graph.disp.Take(ctx, *n.jobFor(why, ask))
	_, err := ask.wait(ctx)
	return err
}

func promptInAFolder(t *testing.T, a *App, name string) (folder string) {
	t.Helper()
	answers := make(chan struct{})
	close(answers)
	useModel(t, a, &fakeModel{gate: answers})
	addOnEvents(t, a, name, name+".prompt", "---\nautonomator.llmProviders: [claude-code]\nautonomator.schedule: \"0 0 1 1 *\"\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n", "")
	folder = t.TempDir()
	changeSetting(t, a, "automations."+name+".folder", folder)
	worked(t, a.TrustNow(name))
	return folder
}

func TestWhatCantRunSaysWhyAndIsWellAsSoonAsItCan(t *testing.T) {
	w := listening{t, testApp(t)}
	work, n := promptInAFolder(t, w.a, "brief"), w.a.graph.automation("brief")
	setEnabled(t, w.a, "brief", true)
	provider := func(on bool) error {
		_, err := asked(w.a).SetEnabled(Providers, claudecode.Name, on)
		return err
	}
	at := time.Now()
	for says, c := range map[string]struct{ goes, comesBack func() error }{
		"its folder " + work + " doesn't exist": {func() error { return os.Remove(work) }, func() error { return os.Mkdir(work, 0o700) }},
		"none of its providers":                 {func() error { return provider(false) }, func() error { return provider(true) }},
	} {
		worked(t, c.goes())
		w.checks(n)
		if err := w.comesDue("brief", at); err == nil || !strings.Contains(err.Error(), says) || n.lastRun() != nil {
			t.Fatalf("%s: %v, recorded as %+v", says, err, n.lastRun())
		}
		if v := ok(asked(w.a).HookView("brief"))(t); entryOf(t, w.a, "brief").Health != red || v.NextRunAt != nil || len(v.Unmet) != 1 || !strings.Contains(v.Unmet[0].String(), says) {
			t.Errorf("%s: it's %s, runs next at %v, and won't run for %v", says, entryOf(t, w.a, "brief").Health, v.NextRunAt, v.Unmet)
		}
		at = at.Add(time.Minute)
		worked(t, c.comesBack())
		n.triesFirst(t.Context())
		if err := n.canStart(); err != nil {
			t.Errorf("it could run again, and doesn't: %v", err)
		}
		if e := entryOf(t, w.a, "brief"); e.Health == red || e.NextRunAt == nil {
			t.Errorf("it can run again, and it's %s, next at %v: %+v", e.Health, e.NextRunAt, e.Problems)
		}
	}
}

func TestWhatItReliesOnIsCheckedBeforeItRuns(t *testing.T) {
	a := testApp(t)
	promptInAFolder(t, a, "analysis")
	setEnabled(t, a, "analysis", false)
	trustedProgram(t, a, "report", "relies-on: [analysis]\n", "true\n")
	setEnabled(t, a, "report", true)
	a.graph.savedAtStop()
	b := a.reloaded(t)
	if isChecked(b.graph.automation("analysis")) {
		t.Fatal("analysis is checked already, so this tests nothing")
	}
	if err := (listening{t, b}).runs("report"); err == nil || !strings.Contains(err.Error(), "analysis is paused") {
		t.Fatalf("it relies on one that's paused: %v", err)
	}
}

func TestWhatComesWhileSomethingIsRedNeitherHurriesAnActuatorNorPausesIt(t *testing.T) {
	a := testApp(t)
	in := t.TempDir()
	log, slow, over := filepath.Join(in, "starts"), filepath.Join(in, "slow"), filepath.Join(in, "over")
	addApp(t, a, "bridge", "false\n", "echo start >> '"+log+"'\n[ ! -e '"+slow+"' ] || until [ -e '"+over+"' ]; do sleep 0.02; done\nexit 1\n", true)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "sleep 100\n")
	addOnEvents(t, a, "notes", "hook.yaml", recordingHook+"needs: [bridge]\nrate: 2\n", "true\n")
	setEnabled(t, a, "notes", true)
	p, n, came := listen(t, a), a.graph.automation("notes"), 0
	worked(t, a.graph.follows(t.Context(), aCheck.to(a.graph.theApp())))
	comes := func() {
		came++
		p.prints("cal", []occurrence.Observed{event(fmt.Sprint(came), "meeting.started", time.Now())})
	}
	letPass := func() bool { return !a.graph.runsOrWillRun("notes") && len(n.owes().events) == came }
	for range LoopFactor * 2 {
		comes()
		eventually(t, "it isn't left waiting", letPass)
	}
	if got := starts(log); got != 1 || n.lastRun() != nil {
		t.Errorf("its app was started %d times within minutes, and it's recorded as %+v", got, n.lastRun())
	}
	touch(t, slow)
	byHand := make(chan error, 1)
	go func() { byHand <- (listening{t, a}).runs("notes") }()
	eventually(t, "run by hand, its app isn't started", func() bool { return starts(log) == 2 })
	comes()
	time.Sleep(200 * time.Millisecond)
	touch(t, over)
	eventually(t, "it isn't left waiting", letPass)
	if err := <-byHand; err == nil || starts(log) != 2 {
		t.Errorf("run by hand: %v, and due meanwhile, its app was started %d times", err, starts(log))
	}
	if !n.enabled() || n.lastRun() != nil {
		t.Errorf("never run while its app was red, it's paused for being due too often: %+v", n.lastRun())
	}
}

func TestEverythingThatStopsARunIsToldEvenIfItsWellAgainAtOnce(t *testing.T) {
	a := testApp(t)
	for _, app := range []string{"bridge", "photos"} {
		addApp(t, a, app, "false\n", "exit 1\n", true)
	}
	addOnEvents(t, a, "backup", "routine.yaml", "executable: ./act\nwrites: false\nneeds: [bridge, photos]\n", "true\n")
	setEnabled(t, a, "backup", true)
	w := listening{t, a}
	for _, name := range []string{"bridge", "photos"} {
		app := a.graph.externalApp(name)
		w.checks(app)
		if err := actsOnItsGoal(a.graph, app); err == nil {
			t.Fatalf("%s opened, so this tests nothing", name)
		}
	}
	const fails = " open: its start script failed: it exited with status 1"
	w.stopped("backup", "can't keep bridge"+fails, "can't keep photos"+fails)
	w.stopped("backup")
}

func TestWhatStopsARunThatWaitsDoesTheSameWheneverItsNoticed(t *testing.T) {
	for what, c := range map[string]struct {
		goes   func(t *testing.T, a *App)
		record string
		gaps   int
	}{
		"its stream was paused": {func(t *testing.T, a *App) { ok(asked(a).SetEnabled(Streams, "cal", false))(t) }, "", 0},
		"it was paused":         {func(t *testing.T, a *App) { setEnabled(t, a, "acts", false) }, "not run: it was paused while it waited for its turn", 1},
	} {
		for _, noticed := range []string{"as its turn comes", "while it waits for an app"} {
			t.Run(what+", "+noticed, func(t *testing.T) {
				w := listening{t, testApp(t)}
				photosApp(t, w.a)
				addStream(t, w.a, "cal", "executable: ./watch\nmode: live\n", "sleep 100\n")
				addOnEvents(t, w.a, "acts", "program.yaml", recordingHook+"needs: [photos]\neach-run: stands-alone\n", "true\n")
				setEnabled(t, w.a, "acts", true)
				g := w.a.graph
				n := g.automation("acts")
				if noticed == "as its turn comes" {
					w.checks(g.externalApp("photos"))
					due := w.due("acts", time.Now())
					c.goes(t, w.a)
					_ = due()
				} else {
					holds := &appsClaimed{by: newAutomation("backup"), hold: []*ExternalApp{g.externalApp("photos")}}
					worked(t, g.writer.apply(holds))
					ran := make(chan error, 1)
					due := w.due("acts", time.Now())
					go func() { ran <- due() }()
					waitUntil(t, "it waiting for its app", func() bool {
						return has(n, runstatus.OutcomeQueued)
					})
					c.goes(t, w.a)
					worked(t, g.writer.apply(appsReleased{holds}))
					if err := <-ran; err == nil {
						t.Error("it ran")
					}
				}
				hearsWhatRan(w.a, "acts")
				recorded := ""
				if r := n.lastRun(); r != nil {
					recorded = r.Reason
				}
				if gaps := ok(asked(w.a).Gaps("acts", time.Now()))(t); recorded != c.record || len(gaps) != c.gaps {
					t.Errorf("recorded %q, with the gaps %+v", recorded, gaps)
				}
			})
		}
	}
}

func TestWhatWaitsAsItsStreamIsPausedRunsOnceItsResumed(t *testing.T) {
	a := testApp(t)
	photosApp(t, a)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
	addOnEvents(t, a, "acts", "program.yaml", recordingHook+"needs: [photos]\neach-run: stands-alone\n", "cat >> got.jsonl\n")
	p := listen(t, a)
	n, tick := a.graph.automation("acts"), ticksOn(t, p)
	streamIs := func(on bool) { ok(asked(a).SetEnabled(Streams, "cal", on))(t) }
	holds := &appsClaimed{by: newAutomation("backup"), hold: []*ExternalApp{a.graph.externalApp("photos")}}
	must(t, a.graph.writer.apply(holds))
	p.prints("cal", []occurrence.Observed{event("1", "meeting.started", time.Now())})
	waitUntil(t, "it waiting for its app", func() bool { return has(n, runstatus.OutcomeQueued) })
	streamIs(false)
	must(t, a.graph.writer.apply(appsReleased{holds}))
	waitUntil(t, "it no longer in line", func() bool { return !a.graph.runsOrWillRun("acts") })
	tick(time.Now())
	p.sequencer.Going.Wait()
	if gaps := ok(asked(a).Gaps("acts", time.Now()))(t); len(gotEvents(a, "acts")) != 0 || n.lastRun() != nil || len(gaps) != 0 || len(n.waits()) != 1 {
		t.Fatalf("its stream paused, it ran for %v, with the gaps %v, and %v waits", gotEvents(a, "acts"), gaps, n.waits())
	}
	streamIs(true)
	waitUntil(t, "its run as its stream is resumed, before the clock ticks again", func() bool {
		return slices.Equal(gotEvents(a, "acts"), []string{"1"}) && n.waitsForNothing()
	})
}

func TestARunWaitsForAConversionThatSetsFilesAsideFirstAndOneByHandHasItDone(t *testing.T) {
	a := testApp(t)
	listen(t, a)
	const days = "version: 1\nfiles:\n  day: {path: days/*.json, keep: forever, schema: {type: object, required: [text]}}\n"
	src := filepath.Join(t.TempDir(), datasets.File)
	writeFile(t, src, days)
	if _, err := ownOf(a).Add(t.Context(), Datasets, "days", src, false); err != nil {
		t.Fatal(err)
	}
	worked(t, ownOf(a).trustOne(Datasets, "days"))
	trustedProgram(t, a, "diary", "datasets: [days]\n", "true\n")
	setEnabled(t, a, "diary", true)
	puts := func(file, content string) {
		file = filepath.Join(string(a.Layout.DatasetFiles("days")), "v1", "files", "days", file)
		writeFile(t, file, content)
		worked(t, os.Chtimes(file, time.Now(), time.Now().Add(-time.Hour)))
	}
	puts("mon.json", `{"text": "a"}`)
	(listening{t, a}).ran("diary")
	puts("stray.json", `{}`)
	a.graph.savedAtStop()
	a = a.reloaded(t)
	in := filepath.Join(a.Layout.Datasets(), "days")
	writeExe(t, in, "migrate", "sed -i s/text/said/ days/*.json\n")
	writeFile(t, filepath.Join(in, datasets.File), strings.NewReplacer("version: 1", "version: 2\nmigrate: ./migrate", "text", "said").Replace(days))
	listen(t, a)
	worked(t, ownOf(a).trustOne(Datasets, "days"))
	w, before := listening{t, a}, lastRunOf(a, "diary").ID
	if err := w.comesDue("diary", time.Now()); err == nil || lastRunOf(a, "diary").ID != before || len(notificationsOf(t, a)) != 0 {
		t.Fatalf("it didn't wait: %v, and I'm told %+v", err, notificationsOf(t, a))
	}
	if err := w.runs("diary"); err != nil || lastRunOf(a, "diary").Outcome != runstatus.OutcomeSuccess || lastRunOf(a, "diary").ID == before {
		t.Fatalf("asked to run by hand, it wasn't converted first: %v", err)
	}
}

func TestWhateverIsRedBelowAnAutomationStopsItsRunsAndIsToldOnce(t *testing.T) {
	w, _ := promptsOnABackend(t, "brief")
	addStream(t, w.a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
	addOnEvents(t, w.a, "backup", "routine.yaml", "executable: ./act\nwrites: false\nschedule: \"0 0 1 1 *\"\n", "true\n")
	addOnEvents(t, w.a, "notes", "hook.yaml", recordingHook, "true\n")
	setEnabled(t, w.a, "backup", true)
	setEnabled(t, w.a, "notes", true)
	w.ran("brief")
	w.ran("backup")
	w.says(nil)

	writeFile(t, w.a.Layout.Config(), "runs: [\n")
	worked(t, w.a.graph.settle(t.Context()))
	w.says(map[string]runstatus.Health{"brief": red, "backup": red}, statusNow(w.a.graph.config()).Red().What.String())
	w.stopped("brief")
	w.stopped("backup")
	w.says(nil)
	writeFile(t, w.a.Layout.Config(), "settings:\n  automations.backup.timeout: 5m\nmcpServers: {}\n")
	worked(t, w.a.graph.settle(t.Context()))
	w.ran("brief")
	w.ran("backup")
	w.says(map[string]runstatus.Health{"brief": runstatus.HealthAttention, "backup": runstatus.HealthAttention}, "config recovered")

	worked(t, fails(w.a, "cal", "it can't connect"))
	notes := w.a.graph.automation("notes")
	notes.triesFirst(t.Context())
	if err := notes.canStart(); err == nil || !strings.Contains(err.Error(), "it can't connect") {
		t.Fatalf("its stream is failing: %v", err)
	}
	w.ran("brief")
}

func TestARunAsksAgainWhatIsRedBelowItBeforeItGivesUp(t *testing.T) {
	url, _ := calServer(t)
	w, cal := promptsOnCal(t, "url: "+url+"\nauth: none\n", "agenda")
	w.checks(cal)
	is := *cal.reach.Load()
	is.unreachable = "it was down"
	worked(t, w.a.change(&changeOf[*Plugin]{cal, func(w state.Write, p *Plugin) error { return p.reach.Holds(w, is) }}))
	if p := statusNow(cal).Red(); p == nil || !strings.Contains(p.What.String(), "can't be reached") {
		t.Fatalf("down: %+v", p)
	}
	w.ran("agenda")
}

func TestItsOwnFailureDoesntKeepAnAutomationFromRunning(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "backup", "routine.yaml", "executable: ./act\nwrites: false\n", "exit 1\n")
	setEnabled(t, a, "backup", true)
	w := listening{t, a}
	for range 2 {
		if err := w.runs("backup"); err == nil || a.graph.automation("backup").lastRun() == nil {
			t.Fatalf("it didn't run: %v, %+v", err, a.graph.automation("backup").lastRun())
		}
	}
}

func TestARunHasAnAppThatDidntOpenTriedAgain(t *testing.T) {
	a := testApp(t)
	in := t.TempDir()
	open, works, log := filepath.Join(in, "open"), filepath.Join(in, "works"), filepath.Join(in, "starts")
	addApp(t, a, "bridge", "[ -e '"+open+"' ]\n", "echo start >> '"+log+"'\n[ -e '"+works+"' ] || exit 1\ntouch '"+open+"'\n", true)
	addOnEvents(t, a, "backup", "routine.yaml", "executable: ./act\nwrites: false\nneeds: [bridge]\nschedule: \"0 * * * *\"\neach-run: stands-alone\n", "true\n")
	hourlyGaps(t, a, "backup", 1)
	startDaemon(t, a, "backup")
	before := starts(log)
	if plan := ok(asked(a).PlanCatchUp("backup", Backfill{}, true, time.Now()))(t); len(plan.Take) != 1 || starts(log) != before {
		t.Fatalf("asked what it would catch up: %+v, and its app was started %d times more", plan, starts(log)-before)
	}
	catchesUp := NewClient(a.Layout).StartCatchUp(t.Context(), "backup", nil)
	if starts(log) != before {
		t.Errorf("asked to catch up, its app was started %d times more", starts(log)-before)
	}
	for asked, err := range map[string]error{"to run": <-byDaemon(a, "backup", false), "to catch up": catchesUp} {
		if err == nil || !strings.Contains(err.Error(), "bridge") {
			t.Fatalf("asked %s, its app doesn't open: %v", asked, err)
		}
	}
	touch(t, works)
	if err := <-byDaemon(a, "backup", false); err != nil {
		t.Fatalf("it would open now: %v", err)
	}
}

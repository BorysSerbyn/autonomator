//go:build unix

package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/datasets"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func (w listening) comesDue(name string, at time.Time) error {
	n := w.a.graph.automation(name)
	why := occurrence.At(name, occurrence.OnEvent, at)
	if def := n.runnable(); def.On != nil {
		why = occurrence.Of(name, occurrence.OnEvent, event(at.Format(time.RFC3339Nano), def.On.Type, at))
	}
	j := waitsInLine(w.a, dispatch.Job{Why: why})
	var admitted bool
	if j.Why, admitted = (admission{n}).Admits(w.t.Context(), j); !admitted {
		return ErrStopped
	}
	return n.carriesOut(w.t.Context(), j)
}

func promptInAFolder(t *testing.T, a *App, name string) (folder string) {
	t.Helper()
	answers := make(chan struct{})
	close(answers)
	useModel(t, a, &fakeModel{gate: answers})
	addOnEvents(t, a, name, name+".prompt", "---\nautonomator.llmProviders: [claude-code]\nautonomator.schedule: \"0 0 1 1 *\"\nautonomator.each-run: stands-alone\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n", "")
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
		if err := w.a.graph.mayCatchUp(t.Context(), n.runnable()); err != nil {
			t.Errorf("it can run again, but not catch up: %v", err)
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

func TestItsRateAndAnActuatorsPaceHoldWhileSomethingIsRed(t *testing.T) {
	a := testApp(t)
	log := filepath.Join(t.TempDir(), "starts")
	addApp(t, a, "bridge", "false\n", "echo start >> '"+log+"'\nexit 1\n", true)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "sleep 100\n")
	addOnEvents(t, a, "notes", "hook.yaml", recordingHook+"needs: [bridge]\nrate: 2\n", "true\n")
	setEnabled(t, a, "notes", true)
	p, n := listen(t, a), a.graph.automation("notes")
	for i := range LoopFactor * 2 {
		p.prints("cal", []occurrence.Observed{event(fmt.Sprint(i), "meeting.started", time.Now())})
		eventually(t, "it wasn't let pass", func() bool {
			return len(n.keptBackSince(time.Now().Add(-time.Hour))) == i+1 && n.toDo().items.Empty()
		})
	}
	if got := starts(log); got != 1 || n.lastRun() != nil {
		t.Errorf("its app was started %d times within minutes, and it's recorded as %+v", got, n.lastRun())
	}
	if err := (listening{t, a}).runs("notes"); err == nil || starts(log) != 2 {
		t.Errorf("run by hand: %v, and its app was started %d times", err, starts(log))
	}
	p.prints("cal", []occurrence.Observed{event("one too many", "meeting.started", time.Now())})
	eventually(t, "due past its rate, it's still on", func() bool { return !n.enabled() })
	if r := n.lastRun(); r == nil || !strings.Contains(r.Reason, "due to run 7 times") {
		t.Fatalf("recorded as %+v", r)
	}
}

func TestARunWaitsForAConversionThatSetsFilesAsideFirst(t *testing.T) {
	a := testApp(t)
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
	told(t, a)
	worked(t, ownOf(a).trustOne(Datasets, "days"))
	if err := (listening{t, a}).comesDue("diary", time.Now()); err != nil || len(notificationsOf(t, a)) != 0 {
		t.Fatalf("it didn't wait: %v, and I'm told %+v", err, notificationsOf(t, a))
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

	worked(t, known(w.a.graph, newStream("cal")).log().Failed("it can't connect", time.Now()))
	notes := w.a.graph.automation("notes")
	if err := notes.canStart(t.Context(), true); err == nil || !strings.Contains(err.Error(), "it can't connect") {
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
	worked(t, w.a.change(&changeOf[*Plugin]{cal, func(p *Plugin) error { return p.reach.holds(is) }}))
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
	open, works := filepath.Join(t.TempDir(), "open"), filepath.Join(t.TempDir(), "works")
	addApp(t, a, "bridge", "[ -e '"+open+"' ]\n", "[ -e '"+works+"' ] || exit 1\ntouch '"+open+"'\n", true)
	addOnEvents(t, a, "backup", "routine.yaml", "executable: ./act\nwrites: false\nneeds: [bridge]\n", "true\n")
	setEnabled(t, a, "backup", true)
	startDaemon(t, a, "backup")
	if err := <-byDaemon(a, "backup", false); err == nil || !strings.Contains(err.Error(), "bridge") {
		t.Fatalf("its app doesn't open: %v", err)
	}
	touch(t, works)
	if err := <-byDaemon(a, "backup", false); err != nil {
		t.Fatalf("it would open now: %v", err)
	}
}

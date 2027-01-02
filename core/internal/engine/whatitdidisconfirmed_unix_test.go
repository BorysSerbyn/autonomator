//go:build unix

package engine

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/datasets"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
)

func TestAnAppJustClosedOrOpenedIsAsTheNextRunNeedsItAndNoOldReadingActsAgain(t *testing.T) {
	a := testApp(t)
	shortAppWait(t)
	p := photosApp(t, a)
	g := pipelineOf(t, a).a.graph
	e := g.externalApp("photos")
	worked(t, g.follows(t.Context(), aCheck.to(e)))
	claims := func(c *appsClaimed) func() { return ok(g.claim(t.Context(), c))(t) }
	holds := &appsClaimed{by: newAutomation("backup"), hold: []*ExternalApp{e}}
	opens := claims(holds)
	if !e.running.Load().says(true) || appRunning(a, "photos") {
		t.Fatal("held closed, it isn't closed, or something looked at it since")
	}
	also := &appsClaimed{by: newAutomation("sync"), hold: []*ExternalApp{e}}
	worked(t, g.appliesAndSettles(t.Context(), also))
	worked(t, g.appliesAndSettles(t.Context(), appsReleased{also}))
	if opens(); !appRunning(a, "photos") || starts(p.stops) != 1 || starts(p.starts) != 1 {
		t.Fatalf("closed %d times, and opened again %d times", starts(p.stops), starts(p.starts))
	}
	claims(holds)
	worked(t, g.writer.apply(appsReleased{holds}))
	leaves := claims(&appsClaimed{by: newAutomation("import"), use: []*ExternalApp{e}})
	if !appRunning(a, "photos") || starts(p.stops) != 2 || starts(p.starts) != 2 {
		t.Fatalf("a run needs it just after it was closed: running %t, closed %d times, opened %d times", appRunning(a, "photos"), starts(p.stops), starts(p.starts))
	}
	leaves()
	if claims(holds); appRunning(a, "photos") {
		t.Fatal("just opened, it isn't closed for the run that holds it")
	}
}

func TestADatasetIsTidiedAndConvertedOnceAndUsableAtTheNextLook(t *testing.T) {
	a := testApp(t)
	const days = "version: 1\nfiles:\n  day: {path: days/*.json, keep: forever, schema: {type: object, required: [text]}}\n"
	src := filepath.Join(t.TempDir(), datasets.File)
	writeFile(t, src, days)
	ok(ownOf(a).Add(t.Context(), Datasets, "days", src, false))(t)
	worked(t, ownOf(a).trustOne(Datasets, "days"))
	g := pipelineOf(t, a).a.graph
	n, files := g.at(Datasets, "days").(*Dataset), string(a.Layout.DatasetFiles("days"))
	rules := filepath.Join(files, "v1", datasets.File)
	looks := func() { worked(t, g.follows(t.Context(), aCheck.to(n))) }
	again := func() { worked(t, g.appliesAndSettles(t.Context(), &everythingChanged{})) }
	looks()
	wrote := ok(os.Stat(rules))(t)
	if again(); !os.SameFile(ok(os.Stat(rules))(t), wrote) {
		t.Error("its rules were written again")
	}
	writeFile(t, filepath.Join(files, "v1", "files", "days", "mon.json"), `{"text": "a"}`)
	looks()
	in, log := filepath.Join(a.Layout.Datasets(), "days"), filepath.Join(t.TempDir(), "log")
	writeExe(t, in, "migrate", "echo >> '"+log+"'\nsed -i s/text/said/ days/*.json\n")
	writeFile(t, filepath.Join(in, datasets.File), strings.NewReplacer("version: 1", "version: 2\nmigrate: ./migrate", "text", "said").Replace(days))
	worked(t, g.settle(t.Context()))
	worked(t, ownOf(a).trustOne(Datasets, "days"))
	looks()
	if is := n.files.Load(); starts(log) != 1 || is.held.Version != 1 {
		t.Fatalf("converted %d times, and it was looked at since: version %d", starts(log), is.held.Version)
	}
	writeExe(t, in, "migrate", "echo >> '"+log+"'\nexit 1\n")
	worked(t, g.settle(t.Context()))
	worked(t, ownOf(a).trustOne(Datasets, "days"))
	if again(); starts(log) != 1 || n.tendedBy().anActuatorFailed() {
		t.Errorf("by the old reading it was converted again: %d times, %+v", starts(log), verdictNow(n).Problems)
	}
	looks()
	if _, err := n.usable(); err != nil || n.files.Load().held.Version != 2 {
		t.Errorf("looked at after it was converted: %v, version %d", err, n.files.Load().held.Version)
	}
}

func TestACommandLooksAtNothingThatFailedBeforeIt(t *testing.T) {
	a, ranIt := testApp(t), filepath.Join(t.TempDir(), "asked")
	shortAppWait(t)
	addApp(t, a, "shut", "echo >> '"+ranIt+"'\nexit 1\n", "true\n", true)
	addOnEvents(t, a, "viewer", "program.yaml", "executable: ./act\nwrites: false\nschedule: \"0 9 * * *\"\nneeds: [shut]\n", "true\n")
	const days = "version: 1\nfiles:\n  day: {path: days/*.json, keep: forever, schema: {type: object}}\n"
	src := filepath.Join(t.TempDir(), datasets.File)
	writeFile(t, src, days)
	ok(ownOf(a).Add(t.Context(), Datasets, "days", src, false))(t)
	worked(t, ownOf(a).trustOne(Datasets, "days"))
	g := pipelineOf(t, a).a.graph
	setEnabled(t, a, "viewer", true)
	shut, files := g.externalApp("shut"), g.at(Datasets, "days").(*Dataset)
	looks := func() { worked(t, g.follows(t.Context(), aCheck.to[thing](shut, files))) }
	looks()
	writeFile(t, filepath.Join(string(a.Layout.DatasetFiles("days")), "v1", "files", "days", "mon.json"), "{}")
	in := filepath.Join(a.Layout.Datasets(), "days")
	writeExe(t, in, "migrate", "exit 1\n")
	writeFile(t, filepath.Join(in, datasets.File), strings.Replace(days, "version: 1", "version: 2\nmigrate: ./migrate", 1))
	worked(t, g.settle(t.Context()))
	worked(t, ownOf(a).trustOne(Datasets, "days"))
	looks()
	if !shut.tendedBy().anActuatorFailed() || !files.tendedBy().anActuatorFailed() {
		t.Fatal("the app opened, or the dataset was converted")
	}
	addOnEvents(t, a, "other", "program.yaml", "executable: ./act\nwrites: false\nschedule: \"0 9 * * *\"\n", "true\n")
	was := starts(ranIt)
	ok(asked(a).ChangeSetting("automations.other.timeout", "7m", false))(t)
	if is := starts(ranIt); is != was {
		t.Errorf("commands that have nothing to do with the app had it asked %d times whether it runs", is-was)
	}
	for _, of := range g.whatsOutdated() {
		t.Errorf("a command has it looked at again: %s", of.Key())
	}
}

func TestANewPATHIsUsedOnceAndAProviderThatMissesItsCLIFindsItAtItsNextLook(t *testing.T) {
	installed := filepath.SplitList(os.Getenv("PATH"))[0]
	t.Setenv("PATH", t.TempDir())
	a := testApp(t)
	addProvider(t, a, "claude-code", nil)
	tick := ticksOn(t, pipelineOf(t, a))
	g := a.graph
	missing := func() bool { return evaluating.Now(g.aProvidersCLIIsMissing()) }
	minute := time.Now().Truncate(time.Minute)
	next := func() {
		minute = minute.Add(time.Minute)
		tick(minute)
		g.sequencer.Going.Wait()
	}
	if next(); !missing() {
		t.Fatal("its CLI is found before it's there")
	}
	readLoginShellPath = func() (string, error) { return installed, nil }
	t.Cleanup(func() { readLoginShellPath = func() (string, error) { return "", nil } })
	next()
	ran := hooksThatRan(t, g)
	next()
	worked(t, g.appliesAndSettles(t.Context(), &everythingChanged{}))
	g.sequencer.Going.Wait()
	if ran := ran(); missing() || slices.Contains(ran, g.loginShell().keeper.Name()) {
		t.Errorf("its CLI is missing: %t; the PATH was used again: %t", missing(), slices.Contains(ran, g.loginShell().keeper.Name()))
	}
}

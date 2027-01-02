//go:build unix

package engine

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

func TestAProvidersClosedAppIsItsProblemWhileItsEnabled(t *testing.T) {
	a := testApp(t)
	shortAppWait(t)
	open, works := filepath.Join(t.TempDir(), "open"), filepath.Join(t.TempDir(), "works")
	addApp(t, a, "server", "[ -e '"+open+"' ]\n", "[ -e '"+works+"' ] || exit 1\ntouch '"+open+"'\n", true)
	writePrompt(t, a, "brief", "autonomator.outcome: {done: Done, nothingToDo: []}\n")
	setEnabled(t, a, "brief", false)
	set := func(key, value string) {
		t.Helper()
		if _, err := asked(a).SetSetting(key, value); err != nil {
			t.Fatal(err)
		}
	}
	set("apps.keep-open", "false")
	addProvider(t, a, "mine", map[string]string{"url": "http://localhost:1/v1", "model": "small", "app": "server"})
	set("automations.brief.llmProviders", "mine")
	pipelineOf(t, a)
	look := func() {
		t.Helper()
		providerChecked(t, a)
		e := a.graph.externalApp("server")
		if err := a.graph.run(t.Context(), e.checker); err != nil {
			t.Fatal(err)
		}
		told(t, a)
	}
	const closed = "the provider mine needs the app server running, and it isn't"
	red := func() bool {
		t.Helper()
		return problemSaying(judgedStatus(t, a, time.Now()).Reaching(), closed) != nil
	}
	look()
	if !red() {
		t.Fatalf("closed, and not red though no automation that's on uses it: %+v", judgedStatus(t, a, time.Now()).Reaching())
	}
	setEnabled(t, a, "brief", true)
	brief, _ := a.InstalledAutomation("brief")
	if ps := a.Assess(brief).Problems(); !slices.ContainsFunc(ps, func(p problem.Problem) bool { return p.What.String() == closed && p.Quiet }) {
		t.Fatalf("a prompt has its provider's problem, quietly: %+v", ps)
	}
	if _, err := asked(a).Delete(Apps, "server"); err == nil || !strings.Contains(err.Error(), "needed by the provider mine") {
		t.Fatalf("deleted the app a provider needs: %v", err)
	}
	setEnabled(t, a, "brief", false)
	worked(t, asked(a).EnableProvider("mine", false))
	touch(t, works)
	look()
	if keepAppOpen(a, "server"); red() || exists(open) {
		t.Fatalf("its provider is disabled: red %t, open %t", red(), exists(open))
	}
	worked(t, asked(a).EnableProvider("mine", true))
	look()
	if red() || !exists(open) {
		t.Fatalf("its provider is enabled, though no automation that's on uses it and apps.keep-open is off: red %t, open %t", red(), exists(open))
	}
	set("providers.mine.app", "")
	_ = os.Remove(open)
	look()
	if keepAppOpen(a, "server"); red() || exists(open) {
		t.Fatal("no longer the provider's app, and still its problem")
	}
}

func TestAnAppThatsSeenToHaveClosedIsReopened(t *testing.T) {
	a := testApp(t)
	open, log := filepath.Join(t.TempDir(), "open"), filepath.Join(t.TempDir(), "started")
	addApp(t, a, "server", "[ -e '"+open+"' ]\n", "touch '"+open+"'\necho >> '"+log+"'\n", true)
	writePrompt(t, a, "brief", "autonomator.outcome: {done: Done, nothingToDo: []}\n")
	addProvider(t, a, "mine", map[string]string{"url": "http://localhost:1/v1", "app": "server"})
	startDaemon(t, a, "brief")
	openAfter := func(opened int) {
		t.Helper()
		eventually(t, "closed, it wasn't reopened", func() bool { return starts(log) == opened && exists(open) })
		_ = a.graph.onceDone(context.Background(), a.graph.externalApp("server").keeper)
		eventually(t, "opened, it's still seen as closed", func() bool { return a.graph.externalApp("server").running.Load().says(true) })
	}
	openAfter(1)
	for closed := range 3 {
		_ = os.Remove(open)
		_ = a.graph.run(context.Background(), a.graph.externalApp("server").checker)
		openAfter(closed + 2)
	}
}

func TestAnAppThatDoesntStayOpenIsntLookedAtEachSecondForGood(t *testing.T) {
	shortAppWait(t)
	a := testApp(t)
	dir := t.TempDir()
	open, looked := filepath.Join(dir, "open"), filepath.Join(dir, "looked")
	addApp(t, a, "server", "echo >> '"+looked+"'\nrm '"+open+"'\n", "touch '"+open+"'\n", true)
	writePrompt(t, a, "brief", "autonomator.outcome: {done: Done, nothingToDo: []}\n")
	addProvider(t, a, "mine", map[string]string{"url": "http://localhost:1/v1", "app": "server"})
	startDaemon(t, a, "brief")
	eventually(t, "it was never opened", func() bool { return a.graph.externalApp("server").goal.Load().isUnmet() && starts(looked) > 1 })
	time.Sleep(200 * time.Millisecond)
	was := starts(looked)
	for range 5 {
		piledUp := []occurrence.Observed{event("1", time.Second.String(), time.Now()), event("2", time.Second.String(), time.Now())}
		must(t, a.graph.sequencer.Heard(t.Context(), eventsOn(eachSecond, piledUp...)...)(t.Context()))
	}
	if time.Sleep(2500 * time.Millisecond); starts(looked) > was+1 {
		t.Fatalf("looked at %d times in 2.5 s", starts(looked)-was)
	}
}

func TestTheAppOfAProviderIsOpenedByTheTimeItsSet(t *testing.T) {
	a := testApp(t)
	open := filepath.Join(t.TempDir(), "open")
	addApp(t, a, "server", "[ -e '"+open+"' ]\n", "touch '"+open+"'\n", true)
	slowed(t, a, 60*time.Millisecond, "keep server open")
	addProvider(t, a, "mine", map[string]string{"url": "http://localhost:1/v1"})
	if _, err := asked(a).SetSetting("providers.mine.app", "server"); err != nil {
		t.Fatal(err)
	}
	if !exists(open) {
		t.Fatal("set as the provider's app, and not open by then")
	}
}

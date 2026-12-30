//go:build unix

package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAProvidersClosedAppIsAProblemOnlyWhileAnAutomationUsesIt(t *testing.T) {
	a := testApp(t)
	shortAppWait(t)
	open := filepath.Join(t.TempDir(), "open")
	addApp(t, a, "server", "[ -e '"+open+"' ]\n", "touch '"+open+"'\n", true)
	writePrompt(t, a, "brief", "autonomator.outcome: {done: Done, nothingToDo: []}\n")
	setEnabled(t, a, "brief", false)
	addProvider(t, a, "mine", map[string]string{"url": "http://localhost:1/v1", "model": "small", "app": "server"})
	set := func(key, value string) {
		t.Helper()
		if _, err := asked(a).SetSetting(key, value); err != nil {
			t.Fatal(err)
		}
	}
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
	if keepAppOpen(a, "server"); red() || exists(open) {
		t.Fatalf("no automation that's on uses it: red %t, open %t", red(), exists(open))
	}
	set("apps.keep-open", "false")
	setEnabled(t, a, "brief", true)
	look()
	if !red() {
		t.Fatalf("closed, and not red: %+v", judgedStatus(t, a, time.Now()).Reaching())
	}
	brief, _ := a.InstalledAutomation("brief")
	if ps := a.Assess(brief).Problems(); len(ps) != 1 || ps[0].What.String() != closed || ps[0].Blocks || !ps[0].Quiet {
		t.Fatalf("a prompt has its provider's problem, which doesn't stop the run that opens the app: %+v", ps)
	}
	set("apps.keep-open", "true")
	look()
	if red() || !exists(open) {
		t.Fatal("open again, and still red")
	}
	if _, err := asked(a).Delete(Apps, "server"); err == nil || !strings.Contains(err.Error(), "needed by the provider mine") {
		t.Fatalf("deleted the app a provider needs: %v", err)
	}
	set("providers.mine.app", "")
	_ = os.Remove(open)
	look()
	if keepAppOpen(a, "server"); red() || exists(open) {
		t.Fatal("no longer the provider's app, and still its problem")
	}
}

func TestAnAppThatClosesAgainAtOnceIsReopened(t *testing.T) {
	a := testApp(t)
	open, log := filepath.Join(t.TempDir(), "open"), filepath.Join(t.TempDir(), "started")
	addApp(t, a, "server", "[ -e '"+open+"' ]\n", "touch '"+open+"'\necho >> '"+log+"'\n", true)
	writePrompt(t, a, "brief", "autonomator.outcome: {done: Done, nothingToDo: []}\n")
	addProvider(t, a, "mine", map[string]string{"url": "http://localhost:1/v1", "app": "server"})
	if _, err := asked(a).SetSetting("automations.brief.llmProviders", "mine"); err != nil {
		t.Fatal(err)
	}
	startDaemon(t, a, "brief")
	openAfter := func(opened int) {
		t.Helper()
		eventually(t, "closed, it wasn't reopened and seen to be", func() bool {
			r := a.graph.externalApp("server").running.Load()
			return starts(log) == opened && r != nil && *r
		})
	}
	openAfter(1)
	for closed := range 3 {
		_ = os.Remove(open)
		_ = a.graph.run(context.Background(), a.graph.externalApp("server").checker)
		openAfter(closed + 2)
	}
}

func TestTheAppOfAProviderInUseIsOpenedByTheTimeItsSet(t *testing.T) {
	a := testApp(t)
	open := filepath.Join(t.TempDir(), "open")
	addApp(t, a, "server", "[ -e '"+open+"' ]\n", "touch '"+open+"'\n", true)
	writePrompt(t, a, "brief", "autonomator.outcome: {done: Done, nothingToDo: []}\n")
	slowed(t, a, 60*time.Millisecond, "keep server open")
	addProvider(t, a, "mine", map[string]string{"url": "http://localhost:1/v1"})
	for _, set := range [][2]string{{"automations.brief.llmProviders", "mine"}, {"providers.mine.app", "server"}} {
		if _, err := asked(a).SetSetting(set[0], set[1]); err != nil {
			t.Fatal(err)
		}
	}
	if r := a.graph.externalApp("server").running.Load(); !exists(open) || r == nil || !*r {
		t.Fatal("set as the provider's app, and not open by then")
	}
}

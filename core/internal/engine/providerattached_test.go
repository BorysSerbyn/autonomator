//go:build unix

package engine

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestHavingNoProviderIsSetupUnlessNoneIsNeeded(t *testing.T) {
	a := testApp(t)
	pipelineOf(t, a)
	c := asked(a)
	said := func() (out string) {
		t.Helper()
		told(t, a)
		for _, p := range verdictNow(a.graph.config()).Problems {
			if !p.Setup || p.Severity != problem.Attention {
				t.Errorf("not a yellow setup problem: %+v", p)
			}
			out = p.What.String()
		}
		return out
	}
	if got := said(); got != "" {
		t.Fatalf("one is set up and chosen: %q", got)
	}
	ok(c.ChangeSetting("llm.backend", "", true))(t)
	if got := said(); got != "no model backend is chosen yet" {
		t.Fatalf("one is set up, and none chosen: %q", got)
	}
	ok(c.Delete(Providers, testProvider))(t)
	if got := said(); got != "No provider is set up" {
		t.Fatalf("none is set up: %q", got)
	}
	ok(c.SetSetting("llm.needs-provider", "false"))(t)
	if got := said(); got != "" {
		t.Fatalf("none is needed: %q", got)
	}
}

func TestAPromptWithNoProviderToRunOnIsRedItself(t *testing.T) {
	a := testApp(t)
	c := asked(a)
	pipelineOf(t, a)
	writePrompt(t, a, "brief", "autonomator.outcome: {done: Done, nothingToDo: []}\n")
	addOnEvents(t, a, "backup", "routine.yaml", "executable: ./act\nwrites: false\n", "true\n")
	trusts(t, a, Hooks, "backup")
	why := func(name string) string {
		t.Helper()
		told(t, a)
		rd := ok(a.graph.assess(name))(t)
		if err := rd.Err(); err != nil {
			return err.Error()
		}
		return ""
	}
	if got := why("brief"); got != "" || a.graph.automation("brief").provider() != a.graph.provider(testProvider) {
		t.Fatalf("it has one: %q", got)
	}
	worked(t, c.EnableProvider(testProvider, false))
	if got := why("brief"); !strings.Contains(got, "brief: the provider test is disabled") || !strings.Contains(got, "providers enable test") {
		t.Fatalf("its only one is disabled: %q", got)
	}
	if n := published(&judgedStatus(t, a, time.Now()).Status, a.graph.provider(testProvider).Key()); n.Status.Health != runstatus.HealthNone && len(n.Problems) != 0 {
		t.Fatalf("a disabled provider has a problem: %+v", n)
	}
	worked(t, c.EnableProvider(testProvider, true))
	if got := why("brief"); got != "" {
		t.Fatalf("enabled again: %q", got)
	}
	worked(t, os.WriteFile(a.Layout.in("providers", "test.yaml"), []byte("url: [nonsense\n"), 0o600))
	if got := why("brief"); !strings.Contains(got, "the provider test doesn't load") {
		t.Fatalf("one that doesn't load is still its provider: %q", got)
	}
	ok(c.ChangeSetting("llm.backend", "", true))(t)
	if got := why("brief"); !strings.Contains(got, "no model backend is chosen yet") {
		t.Fatalf("none chosen: %q", got)
	}
	if got := why("backup"); got != "" {
		t.Fatalf("a program needs none: %q", got)
	}
}

func TestABackendThatNoProviderCanBeIsFixedByChoosingAnother(t *testing.T) {
	a := testApp(t)
	for _, name := range []string{"api", "none"} {
		if _, why := a.connectionOf(name); why == nil || strings.Contains(why.Fix.String(), "providers add") || !strings.Contains(why.Fix.String(), "setup --backend") {
			t.Errorf("%s: %+v", name, why)
		}
	}
}

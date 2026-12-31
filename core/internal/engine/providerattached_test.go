//go:build unix

package engine

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestHavingNoProviderEnabledIsSetupUnlessNoneIsNeeded(t *testing.T) {
	a := testApp(t)
	pipelineOf(t, a)
	c := asked(a)
	said := func() (out string) {
		t.Helper()
		told(t, a)
		for _, p := range statusNow(a.graph.theApp()).Combined {
			if !p.Setup || p.Severity != problem.Attention {
				t.Errorf("not a yellow setup problem: %+v", p)
			}
			out = p.What.String()
		}
		return out
	}
	if got := said(); got != "" {
		t.Fatalf("one is enabled: %q", got)
	}
	worked(t, c.EnableProvider(testProvider, false))
	if got := said(); got != "No provider is enabled" {
		t.Fatalf("one is set up, and disabled: %q", got)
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

func TestProvidersThatFitNoAutomationAreOneThingToSetUp(t *testing.T) {
	known := api.KnownAPIs
	t.Cleanup(func() { api.KnownAPIs = known })
	api.KnownAPIs = slices.DeleteFunc(slices.Clone(known), func(k api.KnownAPI) bool { return k.Connection == api.Apple })
	a := testApp(t)
	pipelineOf(t, a)
	c := asked(a)
	sets := func(name, providers string) {
		t.Helper()
		ok(c.SetSetting("automations."+name+".llmProviders", providers))(t)
	}
	left := func() (out []string) {
		t.Helper()
		told(t, a)
		for _, p := range ok(setupOf(a.graph))(t).Problems {
			if p.Step.Title == "" || !strings.HasPrefix(p.Step.Title, "Review ") {
				out = append(out, p.Step.Title+": "+p.Step.Detail+" "+p.Fix)
			}
		}
		return out
	}
	is := func(want ...string) {
		t.Helper()
		if got := left(); !slices.Equal(got, want) {
			t.Errorf("left to set up:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
	writePrompt(t, a, "standup", "")
	writePrompt(t, a, "brief", "")
	is()
	sets("standup", "claude-code, codex")
	is("No provider works with standup: It can run on Claude Code or Codex. add one it can run on: `autono providers add claude-code` or `autono providers add codex`")
	sets("brief", "codex")
	is("No provider works with brief and standup: Both can run on Codex. add one both can run on: `autono providers add codex`")
	sets("standup", "claude-code")
	is("No provider works with brief and standup: They can't all run on the same one. add one that each can run on: `autono providers add codex` or `autono providers add claude-code`")

	sets("standup", testProvider)
	sets("brief", "apple")
	is("No provider works with brief: Only Apple Intelligence does, and this computer can't have it. Another can be listed on an automation's page. list another for brief: `autono settings set automations.brief.llmProviders <providers>`")
	sets("brief", "codex")
	worked(t, c.EnableProvider(testProvider, false))
	is(testProvider+" is disabled: standup has no enabled provider to run on. autono providers enable "+testProvider,
		"No provider works with brief: It can run on Codex. add one it can run on: `autono providers add codex`")
	if lacking := ok(c.ProviderOffers(t.Context()))(t).Lacking; len(lacking) != 1 || lacking[0].Name != "brief" {
		t.Errorf("a provider is offered for %+v", lacking)
	}
	setEnabled(t, a, "brief", false)
	is(testProvider + " is disabled: standup has no enabled provider to run on. autono providers enable " + testProvider)
	addProvider(t, a, "desk", map[string]string{"url": "http://localhost:1/v1"})
	worked(t, c.EnableProvider("desk", false))
	sets("standup", "desk, "+testProvider)
	is("desk is disabled: standup has no enabled provider to run on. autono providers enable desk")
	worked(t, c.EnableProvider(testProvider, true))
	is()

	writeUntrusted(t, a, "new", "")
	sets("new", "codex")
	is("No provider works with new: It can run on Codex. add one it can run on: `autono providers add codex`")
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
	if got := why("brief"); !strings.Contains(got, "brief: none of its providers is set up and enabled") || !strings.Contains(got, "automations show brief") {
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
	ok(c.Delete(Providers, testProvider))(t)
	if got := why("brief"); !strings.Contains(got, "none of its providers is set up and enabled") {
		t.Fatalf("its only one is removed: %q", got)
	}
	if got := why("backup"); got != "" {
		t.Fatalf("a program needs none: %q", got)
	}
}

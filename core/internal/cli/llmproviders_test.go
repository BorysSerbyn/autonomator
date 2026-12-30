//go:build unix

package cli

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestAnAutomationsProvidersAreShownSetAndReset(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	server := modelServer(t, "")
	enginetest.AddProvider(t, cfg, "desk", map[string]string{"url": server, "model": "qwen3:8b"})
	enginetest.AddProvider(t, cfg, "spare", map[string]string{"url": server})
	enginetest.WritePrompt(t, a.Layout.Automations(), "brief", "---\nautonomator.llmProviders:\n  - codex\n  - claude-code: {model: opus, effort: high}\n---\nGo. {{> memories}}\n")
	enginetest.Daemon(t, cfg)
	mustCLI(t, cfg, "providers", "check")
	const setting = "automations.brief.llmProviders"
	shown := func(want ...string) *views.LLMProvidersView {
		t.Helper()
		l := cliJSON[views.HookView](t, cfg, "automations", "show", "brief").LLMProviders
		if got := rowsOf(l); !slices.Equal(got, want) {
			t.Fatalf("it lists %q, not %q", got, want)
		}
		return l
	}
	says := func(l *views.LLMProvidersView, text, fix string) {
		t.Helper()
		if len(l.Problems) != 1 || !strings.Contains(l.Problems[0].Text, text) || !strings.Contains(l.Problems[0].Fix, fix) {
			t.Errorf("want %q, fixed by %q: %+v", text, fix, l.Problems)
		}
	}

	authors := []string{"codex (Not set up)", "claude-code model=opus effort=high (Runs on this)"}
	l := shown(authors...)
	if l.Own || !l.InFile || l.CanReset || l.Setting != setting || len(l.Problems) != 0 {
		t.Errorf("the author's: %+v", l)
	}
	if on := l.List[1]; on.Title != "Claude Code" || on.Uses != "opus · high" || !slices.Contains(on.Efforts, "max") {
		t.Errorf("the one it runs on: %+v", on)
	}
	if len(l.Others) != 2 || l.Others[0].Name != "desk" || l.Others[1].Name != "spare" {
		t.Errorf("to add: %+v", l.Others)
	}

	desk := l.Others[0].Add
	mustCLI(t, cfg, append(desk.Command, "--effort", "low")...)
	shown(append(authors, "desk effort=low")...)
	mustCLI(t, cfg, "automations", "provider", "brief", "desk", "--move-up")
	l = shown("codex (Not set up)", "desk effort=low (Runs on this)", "claude-code model=opus effort=high")
	for _, change := range [][]string{append(l.List[2].Change.Command, "--model", "", "--effort", ""), l.List[0].Actions[1].Command} {
		mustCLI(t, cfg, change...)
	}
	cliFails(t, cfg, "codex isn't on its list", "automations", "provider", "brief", "codex", "--remove")
	l = shown("desk effort=low (Runs on this)", "claude-code")
	if !l.Own || !l.CanReset || !strings.Contains(l.About, "in place of the author's") || l.List[0].Uses != "default model · low" || l.List[0].DefaultModel != "qwen3:8b" || len(l.Problems) != 0 {
		t.Errorf("my own: %+v", l)
	}
	mustCLI(t, cfg, "providers", "disable", "desk")
	shown("desk effort=low (Disabled)", "claude-code (Runs on this)")
	mustCLI(t, cfg, "settings", "set", setting, "desk")
	if l := shown("desk (Disabled)"); len(l.Problems) != 1 || l.Problems[0].Actions[0].Label != "Enable desk" {
		t.Errorf("what enables the one it lists: %+v", l.Problems)
	}
	mustCLI(t, cfg, "settings", "set", setting, "desk effort=low, claude-code")
	mustCLI(t, cfg, "providers", "enable", "desk")

	for list, wrong := range map[string][2]string{
		"desk effort=max":           {`desk has no effort "max": it takes none, low, medium, high`, "settings set " + setting},
		"spare":                     {"No model is chosen for spare", "settings set providers.spare.model <model>"},
		"desk model=gpt-oss:20b":    {"desk doesn't have the model gpt-oss:20b", "providers check desk"},
		"claude-code effort=none":   {`Claude Code has no effort "none"`, "settings set " + setting},
		"codex":                     {"None of its providers is set up and enabled", "providers add codex"},
		"claude-code model=gpt-5.5": {},
	} {
		mustCLI(t, cfg, "settings", "set", setting, list)
		v := cliJSON[views.HookView](t, cfg, "automations", "show", "brief")
		if wrong[0] == "" {
			if len(v.LLMProviders.Problems) != 0 {
				t.Errorf("%s: %+v", list, v.LLMProviders.Problems)
			}
			continue
		}
		says(v.LLMProviders, wrong[0], wrong[1])
		if !slices.ContainsFunc(v.Problems, func(p runstatus.Reason) bool {
			return strings.Contains(p.Text, wrong[0]) || strings.Contains(p.Text, strings.ToLower(wrong[0][:1])+wrong[0][1:])
		}) {
			t.Errorf("%s: not a problem of the automation: %+v", list, v.Problems)
		}
		if !strings.Contains(strings.ToLower(v.WontRun), strings.ToLower(wrong[0])) || len(v.LLMProviders.Blocks) != 1 {
			t.Errorf("%s: %q, %+v", list, v.WontRun, v.LLMProviders.Blocks)
		}
	}
	mustCLI(t, cfg, "settings", "set", setting, "claude-code, desk effort=max, ollama")
	if l := shown("claude-code (Runs on this)", "desk effort=max", "ollama (Not set up)"); len(l.Problems) != 0 || len(l.List[1].CantDo) != 1 || len(l.List[2].CantDo) != 0 {
		t.Errorf("what one further down can't do: %+v", l)
	}
	for list, why := range map[string]string{"": "want providers", "codex, codex": "listed twice", "codex speed=high": `"speed"`} {
		cliFails(t, cfg, why, "settings", "set", setting, list)
	}

	mustCLI(t, cfg, "settings", "set", "providers.desk.url", "http://localhost:1/v1")
	mustCLI(t, cfg, "settings", "set", setting, "desk")
	if on := shown("desk (Runs on this)").List[0]; len(on.Problems) != 1 || on.Problems[0].Text != "Nothing answers at http://localhost:1/v1" {
		t.Errorf("its provider's own problem: %+v", on.Problems)
	}
	if v := cliJSON[views.HookView](t, cfg, "automations", "show", "brief"); v.WontRun != "It won't run: nothing answers at http://localhost:1/v1." || len(v.LLMProviders.Blocks) != 1 {
		t.Errorf("its provider's own problem keeps it from running: %q, %+v", v.WontRun, v.LLMProviders)
	}

	mustCLI(t, cfg, "settings", "reset", setting)
	shown(authors...)
	if out := mustCLI(t, cfg, "automations", "show", "brief"); !strings.Contains(out, "1. codex (Not set up)\n") {
		t.Errorf("in words:\n%s", out)
	}
}

func TestAPromptThatListsNoProviderSaysSoItself(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	enginetest.Daemon(t, cfg)
	mustCLI(t, cfg, "automations", "create", "brief", "--source", "---\nautonomator.outcome: {done: It did it., nothingToDo: []}\n---\nGo. {{> memories}}\n")
	v := cliJSON[views.HookView](t, cfg, "automations", "show", "brief")
	if l := v.LLMProviders; l == nil || l.Own || l.InFile || len(l.List) != 0 || len(l.Problems) != 1 || l.Problems[0].Text != "It lists no provider" {
		t.Fatalf("%+v", v.LLMProviders)
	}
	mustCLI(t, cfg, "automations", "create", "former", "--source", "---\nmodel: opus\nautonomator.effort: high\nautonomator.outcome: {done: It did it., nothingToDo: []}\n---\nGo. {{> memories}}\n")
	if l := cliJSON[views.HookView](t, cfg, "automations", "show", "former").LLMProviders; len(l.Problems) != 1 || !strings.Contains(l.Problems[0].Fix, `"<provider> model=opus effort=high"`) {
		t.Errorf("the model and effort it gives do nothing: %+v", l.Problems)
	}
	mustCLI(t, cfg, "settings", "set", "automations.former.llmProviders", "claude-code")
	if out := mustCLI(t, cfg, "automations", "show", "former"); !strings.Contains(out, "This is your own list. The model and effort in its file aren't used.") {
		t.Errorf("a list of my own leaves the file's unused:\n%s", out)
	}
	mustCLI(t, cfg, "settings", "set", "automations.brief.llmProviders", "claude-code")
	if l := cliJSON[views.HookView](t, cfg, "automations", "show", "brief").LLMProviders; !l.Own || l.CanReset || len(l.Problems) != 0 {
		t.Fatalf("its list is mine, and there's none to go back to: %+v", l)
	}
}

func TestTheProvidersToChooseFromSayTheirModelsAndEfforts(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	enginetest.Daemon(t, cfg)
	mustCLI(t, cfg, "providers", "add", "desk", modelServer(t, ""))
	mustCLI(t, cfg, "providers", "add", "claude-code")
	rows := cliJSON[[]views.ProviderView](t, cfg, "providers", "check")
	of := func(name string) views.ProviderView {
		return rows[slices.IndexFunc(rows, func(p views.ProviderView) bool { return p.Name == name })]
	}
	if p := of("desk"); !slices.Equal(p.Models, []string{"qwen3:8b", "llama3.2:3b"}) || !slices.Equal(p.Efforts, []string{"none", "low", "medium", "high"}) {
		t.Errorf("a server: %q, %q", p.Models, p.Efforts)
	}
	if p := of("claude-code"); !slices.Contains(p.Models, "opus") || slices.Contains(p.Efforts, "none") || !slices.Contains(p.Efforts, "max") {
		t.Errorf("Claude Code: %q, %q", p.Models, p.Efforts)
	}
}

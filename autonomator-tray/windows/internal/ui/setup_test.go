package ui

import (
	"slices"
	"testing"

	"fyne.io/fyne/v2/test"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

func newSetupFor(t *testing.T, replies map[string]string) (*Setup, *fakeCLI, *[]contract.RunStatusTarget) {
	t.Helper()
	f := newFakeCLI(t, replies)
	var opened []contract.RunStatusTarget
	s := NewSetup(f.CLI, window(t), f.follow, now, func(t contract.RunStatusTarget) { opened = append(opened, t) })
	s.Load()
	return s, f, &opened
}

const setupProblems = `{"problems":[
 {"action":"show-setup","text":"Runs with api, but no API key is stored for Anthropic's API",
  "fix":"sign in: autono auth login ollama; or choose another model: autono settings set providers.ollama.model <model>, or URL: autono settings set providers.ollama.url <value>",
  "actions":[{"name":"sign-in","label":"Sign In","command":["auth","login","ollama"]},
   {"name":"set","label":"","command":["settings","set","providers.ollama.model"],"setting":"providers.ollama.model"},
   {"name":"set","label":"","command":["settings","set","providers.ollama.url"],"setting":"providers.ollama.url"}]},
 {"action":"show-run","routine":"standup","section":"routines","review":true,"text":"standup isn't trusted (not trusted yet)",
  "fix":"autono automations trust standup",
  "actions":[{"name":"trust","label":"Review and Trust…","command":["automations","trust","standup","--yes"],"review":true}]},
 {"action":"show-run","routine":"standup","section":"routines","review":true,"text":"the plan's usage can't be read: no plan",
  "fix":"read it from the Claude Code status line instead: autono usage statusline install",
  "actions":[{"name":"install","label":"Install","command":["usage","statusline","install"]}]}]}`

func TestSetupShowsTheSetupProblemsAndTakesTheirFixes(t *testing.T) {
	s, f, opened := newSetupFor(t, map[string]string{
		"setup --json":                           setupProblems,
		"settings list --scope providers --json": `[{"key":"providers.ollama.url","type":"string","valueText":"http://localhost:11434/v1"},{"key":"providers.ollama.model","type":"string"}]`,
		"usage statusline install --json":        "!Claude Code's settings can't be read",
	})
	c := s.Content()
	mustShow(t, c, "Setup", "3 things to set up.", "Runs with api, but no API key is stored for Anthropic's API",
		"standup isn't trusted (not trusted yet)", "providers.ollama.model", "providers.ollama.url")
	test.Tap(button(t, c, "Sign In"))
	f.mustHaveRun(t, "auth login ollama --browser")
	model := entryWith(t, s.Content(), "")
	typed(&model.Entry, "qwen3:8b")
	f.mustHaveRun(t, "settings set --json -- providers.ollama.model qwen3:8b")
	test.Tap(button(t, s.Content(), "Review and Trust…"))
	if f.count("automations trust standup --yes --json") != 0 || len(*opened) != 1 || (*opened)[0].Hook != "standup" || !(*opened)[0].Review {
		t.Fatalf("trusting didn't open its review: %+v", *opened)
	}
	test.Tap(button(t, s.Content(), "Install"))
	mustShow(t, s.Content(), "Claude Code's settings can't be read")
}

func TestSetupDoneAndUnreadable(t *testing.T) {
	done, f, _ := newSetupFor(t, map[string]string{"setup --json": `{"problems":[]}`})
	mustShow(t, done.Content(), "Everything is set up.")
	if slices.Contains(f.ran(), "settings list --scope providers --json") {
		t.Error("settings read with nothing to set")
	}
	broken, _, _ := newSetupFor(t, map[string]string{"setup --json": "!config.yaml: line 3: not a setting"})
	mustShow(t, broken.Content(), "Couldn't read setup", "config.yaml: line 3: not a setting")
}

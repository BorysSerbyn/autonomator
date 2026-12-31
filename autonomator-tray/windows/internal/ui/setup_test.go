package ui

import (
	"slices"
	"testing"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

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
 {"action":"show-setup","text":"no API key is stored for Anthropic's API","title":"Add a key for Anthropic's API","detail":"Nothing can run on it without one.",
  "fix":"autono auth login anthropic",
  "actions":[{"name":"sign-in","label":"Sign In","command":["auth","login","anthropic"]}],
  "button":{"name":"sign-in","label":"Add Key…","command":["auth","login","anthropic"]}},
 {"action":"show-setup","text":"nowhere isn't an http(s) URL","title":"Correct the URL of desk","detail":"Its URL \"nowhere\" isn't an http(s) URL.",
  "fix":"autono settings set providers.desk.url <url>",
  "actions":[{"name":"set","label":"","command":["settings","set","providers.desk.url"],"setting":"providers.desk.url"}]},
 {"action":"show-run","routine":"standup","section":"routines","review":true,"text":"standup isn't trusted (not trusted yet)","title":"Review standup","detail":"It doesn't run until you trust it.",
  "fix":"autono automations trust standup",
  "actions":[{"name":"trust","label":"Review and Trust…","command":["automations","trust","standup","--yes"],"review":true}],
  "button":{"name":"trust","label":"Review and Trust…","command":["automations","trust","standup","--yes"],"review":true}},
 {"action":"show-setup","text":"No provider is set up","title":"No provider is set up","detail":"standup can't run without one.",
  "fix":"add one that prompts can run on: autono providers add claude-code",
  "actions":[{"name":"add","label":"Add Claude Code","command":["providers","add","claude-code"]}],
  "button":{"name":"add","label":"Set Up…","command":["providers","add","claude-code"]}},
 {"action":"show-setup","text":"the plan's usage can't be read: no plan","title":"Read the plan's usage from Claude Code","detail":"Its usage can't be read: no plan.",
  "fix":"read it from the Claude Code status line instead: autono usage statusline install",
  "actions":[{"name":"install","label":"Install","command":["usage","statusline","install"]}],
  "button":{"name":"install","label":"Install","command":["usage","statusline","install"]}}]}`

func TestSetupShowsWhatsLeftAndTakesIt(t *testing.T) {
	s, f, opened := newSetupFor(t, map[string]string{
		"setup --json":                           setupProblems,
		"settings list --scope providers --json": `[{"key":"providers.desk.url","type":"string","valueText":"nowhere"},{"key":"providers.desk.model","type":"string"}]`,
		"providers offers --json":                "@provider-offers.json",
		"providers add claude-code --json":       "!claude-code is taken",
		"auth login anthropic --browser":         "!no key was entered",
		"usage statusline install --json":        "!Claude Code's settings can't be read",
	})
	mustShow(t, s.Content(), "Setup", "5 things to set up.", "Add a key for Anthropic's API", "Nothing can run on it without one.", "Review standup", "No provider is set up", "providers.desk.url")
	mustNotShow(t, s.Content(), "autono")
	mustNotShow(t, s.Content(), "providers.desk.model")
	test.Tap(button(t, s.Content(), "Add Key…"))
	f.mustHaveRun(t, "auth login anthropic --browser")
	mustShow(t, s.Content(), "no key was entered")
	url := entryWith(t, s.Content(), "nowhere")
	typed(&url.Entry, "http://desk:1/v1")
	f.mustHaveRun(t, "settings set --json -- providers.desk.url http://desk:1/v1")
	test.Tap(button(t, s.Content(), "Review and Trust…"))
	if f.count("automations trust standup --yes --json") != 0 || len(*opened) != 1 || (*opened)[0].Hook != "standup" || !(*opened)[0].Review {
		t.Fatalf("trusting didn't open its review: %+v", *opened)
	}
	test.Tap(button(t, s.Content(), "Install"))
	mustShow(t, s.Content(), "Claude Code's settings can't be read")

	test.Tap(button(t, s.Content(), "Set Up…"))
	modal := s.win.Canvas().Overlays().Top()
	mustShow(t, modal, "Set Up a Provider", "Claude Code (works with standup)")
	test.Tap(button(t, modal, "Add"))
	mustShow(t, modal, "claude-code is taken")
	if button(t, modal, "Add").Disabled() {
		t.Error("it can't be tried again")
	}
}

func TestAFailedSignInAfterAddingShowsOnceItsRowComes(t *testing.T) {
	const none, key = `{"problems":[{"action":"show-setup","text":"No provider is set up","title":"No provider is set up","actions":[],
	 "button":{"name":"add","label":"Set Up…","command":["providers","add","claude-code"]}}]}`,
		`{"problems":[{"action":"show-setup","text":"no API key is stored","title":"Add a key for desk","actions":[],
	 "button":{"name":"sign-in","label":"Add Key…","command":["auth","login","desk"]}}]}`
	s, f, _ := newSetupFor(t, map[string]string{
		"setup --json":                                 none,
		"providers offers --json":                      "@provider-offers.json",
		"providers try --json -- http://desk:11434/v1": "@server-tried.json",
		"providers add http://desk:11434/v1 --name localhost --json": `{"name":"desk",
			"signIn":{"actions":[{"name":"sign-in","label":"Add Key…","command":["auth","login","desk"]}]}}`,
		"auth login desk --browser": "!no key was entered",
	})
	test.Tap(button(t, s.Content(), "Set Up…"))
	modal := s.win.Canvas().Overlays().Top()
	all[*widget.Select](modal)[0].SetSelected("Another server")
	typed(all[*widget.Entry](modal)[0], "http://desk:11434/v1")
	test.Tap(button(t, modal, "Add"))
	f.mustHaveRun(t, "auth login desk --browser")
	f.push("setup --json")
	f.answer(t, "setup --json", key)
	f.push("setup --json")
	mustShow(t, s.Content(), "Add a key for desk", "no key was entered")

	f.answer(t, "setup --json", none)
	f.push("setup --json")
	f.answer(t, "setup --json", key)
	f.push("setup --json")
	mustNotShow(t, s.Content(), "no key was entered")
}

func TestAPermissionThatCantBeAskedForSaysWhy(t *testing.T) {
	s, _, _ := newSetupFor(t, map[string]string{
		"setup --json": `{"problems":[{"action":"show-setup","text":"Input Monitoring isn't allowed","title":"Allow Input Monitoring","actions":[],
		 "button":{"name":"allow","label":"Allow…","command":["permissions","request","input-monitoring"]}}]}`,
		"permissions request --json -- input-monitoring": "!the daemon isn't running",
	})
	test.Tap(button(t, s.Content(), "Allow…"))
	mustShow(t, s.Content(), "the daemon isn't running")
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

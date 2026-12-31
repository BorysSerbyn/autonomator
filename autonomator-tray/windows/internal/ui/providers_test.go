package ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

func asked(t *testing.T, s *Settings) fyne.CanvasObject {
	t.Helper()
	top := s.win.Canvas().Overlays().Top()
	if top == nil {
		t.Fatal("nothing is asked")
	}
	return top
}

func typed(e *widget.Entry, text string) {
	e.SetText(text)
	e.OnSubmitted(text)
}

func entryWith(t *testing.T, content fyne.CanvasObject, text string) *commitEntry {
	t.Helper()
	for _, e := range all[*commitEntry](content) {
		if e.Text == text {
			return e
		}
	}
	t.Fatalf("no field holds %q", text)
	return nil
}

func TestProvidersInSettings(t *testing.T) {
	s, f := newSettingsFor(t, map[string]string{
		"settings list --scope app --json":                    "@settings.json",
		"providers list --json":                               "@providers.json",
		"settings set --json -- providers.ollama.url nowhere": "!nowhere isn't an http(s) URL",
	})
	mustShow(t, s.Content(), "Providers", "Claude Code", "Your Claude plan · 3 automations use it", "61% of the week", "Claude Code isn't signed in")
	mustNotShow(t, s.Content(), "Usage limit")
	test.Tap(button(t, s.Content(), "Sign In"))
	f.mustHaveRun(t, "auth login claude-code --browser")

	test.Tap(rowOf(t, s.Content(), "Your Claude plan"))
	mustShow(t, s.Content(), "Session (5h)", "42% used", "Usage limit", "Not signed in")
	limit := entryWith(t, s.Content(), "90")
	typed(&limit.Entry, "75")
	f.mustHaveRun(t, "settings set --json -- providers.claude-code.usage-limit 75")
	test.Tap(button(t, s.Content(), "Remove…"))
	mustShow(t, asked(t, s), "Remove Claude Code?")
	test.Tap(button(t, asked(t, s), "Disable Instead"))
	f.mustHaveRun(t, "providers disable claude-code --json")
	test.Tap(button(t, s.Content(), "Remove…"))
	test.Tap(button(t, asked(t, s), "Remove"))
	f.mustHaveRun(t, "providers remove claude-code --json")
	test.Tap(rowOf(t, s.Content(), "Your Claude plan"))

	test.Tap(rowOf(t, s.Content(), "qwen3:8b at"))
	url := entryWith(t, s.Content(), "http://localhost:11434/v1")
	typed(&url.Entry, "nowhere")
	mustShow(t, s.Content(), "nowhere isn't an http(s) URL")
}

func TestATypedFieldOutlivesWhatsFollowed(t *testing.T) {
	s, f := newSettingsFor(t, map[string]string{"settings list --scope app --json": "[]", "providers list --json": "@providers.json"})
	test.Tap(rowOf(t, s.Content(), "Your Claude plan"))
	s.win.SetContent(s.Content())
	limit := entryWith(t, s.Content(), "90")
	s.win.Canvas().Focus(limit)
	limit.SetText("7")
	f.push("providers list --json")
	if entryWith(t, s.Content(), "7") != limit {
		t.Error("what was being typed is gone")
	}
}

func TestAddingProviders(t *testing.T) {
	s, f := newSettingsFor(t, map[string]string{
		"settings list --scope app --json":             "[]",
		"providers list --json":                        "[]",
		"providers offers --json":                      "@provider-offers.json",
		"providers try --json -- http://desk:11434/v1": "@server-tried.json",
		"providers add http://desk:11434/v1 --name localhost --model qwen3:8b --json": `{"name":"desk",
			"signIn":{"actions":[{"name":"sign-in","label":"Add Key…","command":["auth","login","desk"]}]}}`,
	})
	s.UpdateWords(appWords(t))
	mustShow(t, s.Content(), "Add what your prompts run on")
	test.Tap(button(t, s.Content(), "Set Up…"))
	choice := all[*widget.Select](asked(t, s))[0]
	if want := []string{"Claude Code (works with standup)", "Codex", "Anthropic's API", "Ollama", "Another server"}; !slices.Equal(choice.Options, want) {
		t.Errorf("to choose from: %v", choice.Options)
	}
	if s.win.Canvas().Focused() != choice {
		t.Error("the keyboard isn't on what there is to choose from")
	}
	mustShow(t, asked(t, s), "Claude Code (works with standup)", "Runs on your Claude plan.", "standup can run on it.", "Installed, signed in")
	choice.SetSelected("Codex")
	mustShow(t, asked(t, s), "Installed, not signed in", "standup accepts only Claude Code.")
	button(t, asked(t, s), "Sign In…")
	choice.SetSelected("Claude Code (works with standup)")
	limit := entryWith(t, asked(t, s), "90")
	typed(&limit.Entry, "75")
	test.Tap(button(t, asked(t, s), "Add"))
	f.mustHaveRun(t, "providers add claude-code --usage-limit 75 --json")

	test.Tap(button(t, s.Content(), "Set Up…"))
	all[*widget.Select](asked(t, s))[0].SetSelected("Another server")
	if add := button(t, asked(t, s), "Add"); !add.Disabled() {
		t.Error("a server can be added before its URL is tried")
	}
	typed(all[*widget.Entry](asked(t, s))[0], "http://desk:11434/v1")
	mustShow(t, asked(t, s), "It answers, and asks for a key.", "Default model", "Key")
	model := all[*commitEntry](asked(t, s))[0]
	typed(&model.Entry, "qwen3:8b")
	test.Tap(button(t, asked(t, s), "Add"))
	f.mustHaveRun(t, "providers add http://desk:11434/v1 --name localhost --model qwen3:8b --json", "auth login desk --browser")
	if s.win.Canvas().Overlays().Top() != nil {
		t.Error("still asking once it's added")
	}
}

func TestWhatCantBeAddedOrRead(t *testing.T) {
	s, f := newSettingsFor(t, map[string]string{
		"settings list --scope app --json": "[]", "providers list --json": "[]", "providers offers --json": "!the daemon isn't running",
	})
	test.Tap(button(t, s.Content(), "Set Up…"))
	mustShow(t, asked(t, s), "the daemon isn't running")
	f.answer(t, "providers offers --json", `[{"name":"claude-code","title":"Claude Code","choice":"Claude Code","about":"","added":["claude-code"],"canAdd":false,"settings":[]},
		{"name":"codex","title":"Codex","choice":"Codex","about":"","added":[],"canAdd":false,"nameTaken":true,"suggested":true,"state":"There's already a sign-in called codex","settings":[]}]`)
	test.Tap(button(t, asked(t, s), "Try Again"))
	mustNotShow(t, asked(t, s), "the daemon isn't running")
	mustShow(t, asked(t, s), "There's already a sign-in called codex")
	if options := all[*widget.Select](asked(t, s))[0].Options; !slices.Equal(options, []string{"Codex"}) {
		t.Errorf("to choose from: %v", options)
	}
	if !button(t, asked(t, s), "Add").Disabled() {
		t.Error("one whose name is taken can be added")
	}
}

func withProviders(t *testing.T, change func(*contract.HookView)) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "llm-providers.json"))
	if err != nil {
		t.Fatal(err)
	}
	v := viewIn(t, "routine-standup.json")
	if err := json.Unmarshal(b, &v.LLMProviders); err != nil {
		t.Fatal(err)
	}
	change(&v)
	return marshalled(t, v)
}

func newHookListing(t *testing.T, view string, openSettings func()) (*Hook, *fakeCLI) {
	t.Helper()
	f := newFakeCLI(t, map[string]string{
		"automations show --json -- standup":     view,
		"settings list --routine standup --json": `[{"key":"automations.standup.llmProviders","type":"llm-providers","description":"What it runs on."}]`,
		"providers list --json":                  "@providers.json",
	})
	r := NewHook(f.CLI, window(t), now, "standup", func() {}, func(string) {}, openSettings)
	r.Load()
	return r, f
}

func TestAnAutomationsProviders(t *testing.T) {
	const change = "automations provider standup "
	opened := 0
	r, f := newHookListing(t, withProviders(t, func(v *contract.HookView) { v.WontRun = "It won't run: Claude Code isn't signed in." }), func() { opened++ })
	mustShow(t, r.Content(), "It won't run: Claude Code isn't signed in.", "autono auth login claude-code --browser")
	button(t, r.Content(), "Sign In")
	r.ShowTab(SettingsTab)
	mustShow(t, r.Content(), "It runs on the first one that's set up and enabled.", "Runs on this", "opus · high", "Not set up", "Claude Code isn't signed in")
	mustNotShow(t, r.Content(), "What it runs on.")
	test.Tap(button(t, r.Content(), "Open Settings"))
	if opened != 1 {
		t.Error("Settings didn't open")
	}

	var arrows []*widget.Button
	for _, b := range all[*widget.Button](r.llmProviders.view) {
		if b.Icon == downIcon || b.Icon == upIcon {
			arrows = append(arrows, b)
		}
	}
	if !arrows[0].Disabled() || !arrows[len(arrows)-1].Disabled() {
		t.Error("the first moves up, or the last down")
	}
	test.Tap(arrows[1])
	f.mustHaveRun(t, change+"claude-code --move-down --json")

	test.Tap(rowOf(t, r.Content(), "Runs on this"))
	model := entryWith(t, r.Content(), "opus")
	if model.ActionItem == nil {
		t.Error("no models to choose from")
	}
	typed(&model.Entry, "")
	f.mustHaveRun(t, change+"claude-code --model  --json")
	for _, choose := range all[*widget.Select](r.llmProviders.view) {
		choose.SetSelected("low")
	}
	f.mustHaveRun(t, change+"claude-code --effort low --json")
	r.llmProviders.addMenu().Items[0].Action()
	f.mustHaveRun(t, change+"anthropic --json")
}

func TestAnAutomationWithNoProviderToRunOn(t *testing.T) {
	r, f := newHookListing(t, withProviders(t, func(v *contract.HookView) {
		v.WontRun = "It won't run: none of its providers is set up and enabled."
		p := v.LLMProviders
		p.List, p.Others, p.NoOthers = p.List[1:2], nil, "All those in Settings are listed."
		p.List[0].Actions = nil
		p.Blocks = []contract.SetupProblem{{Actions: []contract.Action{
			{Name: "enable", Label: "Enable Codex", Command: []string{"providers", "enable", "codex"}},
			{Name: "set", Command: []string{"settings", "set", p.Setting}, Setting: p.Setting},
		}}}
	}), func() {})
	mustShow(t, r.Content(), "It won't run: none of its providers is set up and enabled.")
	button(t, r.Content(), "Open Settings")
	test.Tap(button(t, r.Content(), "Enable Codex"))
	f.mustHaveRun(t, "providers enable codex --json")
	r.ShowTab(SettingsTab)
	mustShow(t, r.Content(), "All those in Settings are listed.")
	for _, b := range all[*widget.Button](r.llmProviders.view) {
		if (b.Icon != nil || b.Text == "Add…") && !b.Disabled() {
			t.Errorf("its only one can be moved or removed, or there's another to add: %q", b.Text)
		}
	}
}

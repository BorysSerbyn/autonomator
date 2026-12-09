package ui

import (
	"slices"
	"testing"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

func newSetupFor(t *testing.T, replies map[string]string) (*Setup, *fakeCLI, *[]string) {
	t.Helper()
	f := newFakeCLI(t, replies)
	var opened []string
	s := NewSetup(f.CLI, window(t), now, func(r string) { opened = append(opened, r) })
	s.Load()
	return s, f, &opened
}

func TestSetupStepsRenderFromSetupJSON(t *testing.T) {
	s, f, _ := newSetupFor(t, map[string]string{
		"setup --json":                          "@setup-claude-code.json",
		"settings list --scope app --json":      "@settings.json",
		"routines trust standup --check --json": "@trust.json",
		"routines trust digest --check --json":  "@trust.json",
	})
	c := s.Content()
	mustShow(t, c, "Setup", "4 steps to go.",
		"Templates", "Routines installed: digest, standup",
		"Model backend", "Runs with claude-code, but Claude Code isn't installed", "Which backend should run your routines?",
		"Claude Code connection",
		"Turn on routines", "0 of 2 on", "Turn on digest", "Turn on standup",
		"Trust standup to run for real with what it can reach", "Servers", "Tools",
		"Tinted tools write (they're intercepted in dry runs).")
	mustNotShow(t, c, "First, on its own: which of the templates' projects")
	if n := len(buttons(c, "Trust and Turn On")); n != 2 {
		t.Errorf("%d Turn On buttons", n)
	}
	if !slices.Contains(texts(c), "Done") {
		t.Error("no Done tag")
	}
	radios := all[*widget.RadioGroup](c)
	if len(radios) != 1 || radios[0].Selected != "api" ||
		!slices.Equal(radios[0].Options, []string{"claude-code", "api", "codex"}) {
		t.Fatalf("backend picker: %d %q %q", len(radios), radios[0].Selected, radios[0].Options)
	}
	f.mustHaveRun(t, "mcp connect --json")
	test.Tap(button(t, c, "Check Again"))
	if n := f.count("mcp connect --json"); n != 1 {
		t.Errorf("mcp connect ran %d times", n)
	}
	if n := f.count("setup --json"); n < 3 {
		t.Errorf("setup read %d times", n)
	}
	test.Tap(button(t, s.Content(), "Connect"))
	if n := f.count("mcp connect --json"); n != 2 {
		t.Errorf("Connect: mcp connect ran %d times", n)
	}
}

func TestStepsAndGroupsOpenAndClose(t *testing.T) {
	s, _, _ := newSetupFor(t, map[string]string{
		"setup --json":                          "@setup-claude-code.json",
		"templates list --json":                 "@templates.json",
		"routines trust standup --check --json": "@trust.json",
		"routines trust digest --check --json":  "@trust.json",
	})
	test.Tap(rowOf(t, s.Content(), "Routines installed"))
	mustShow(t, s.Content(), "Templates for any project are below")
	mustNotShow(t, s.Content(), "First, on its own: which of the templates' projects")
	test.Tap(rowOf(t, s.Content(), "Turn on routines"))
	mustNotShow(t, s.Content(), "Turn on standup")
	test.Tap(rowOf(t, s.Content(), "Turn on routines"))
	test.Tap(rowOf(t, s.Content(), "Turn on standup"))
	if n := len(buttons(s.Content(), "Trust and Turn On")); n != 1 {
		t.Errorf("%d Turn On buttons with standup closed", n)
	}
}

func TestTurnOnTrustsAndResumes(t *testing.T) {
	s, f, _ := newSetupFor(t, map[string]string{
		"setup --json":                          "@setup-claude-code.json",
		"routines trust standup --check --json": "@trust.json",
		"routines trust digest --check --json":  "@trust.json",
	})
	f.mustHaveRun(t, "routines trust standup --check --json", "routines trust digest --check --json")
	mustShow(t, s.Content(), "notify", "notify_me")
	test.Tap(buttons(s.Content(), "Trust and Turn On")[1])
	f.mustHaveRun(t, "routines trust standup --yes --resume --json")
}

func TestTurnOnSignsInFromTheReview(t *testing.T) {
	s, f, _ := newSetupFor(t, map[string]string{
		"setup --json":                          "@setup-claude-code.json",
		"routines trust standup --check --json": `{"routine":"standup","surface":{"servers":["tracker"],"tools":[]},"changes":[],"trusted":true,"signIns":[{"name":"tracker","kind":"remote"}]}`,
		"routines trust digest --check --json":  "@trust.json",
	})
	mustShow(t, s.Content(), "tracker needs signing in")
	test.Tap(button(t, s.Content(), "Sign In…"))
	f.mustHaveRun(t, "auth login tracker --browser --kind remote")
	if len(buttons(s.Content(), "Turn On")) != 1 {
		t.Error("a trusted routine's review doesn't just Turn On")
	}
}

func TestBackendPickerAndItsSettings(t *testing.T) {
	s, f, _ := newSetupFor(t, map[string]string{
		"setup --json":                     "@setup-first.json",
		"settings list --scope app --json": "@settings.json",
		"templates list --json":            "@templates.json",
	})
	c := s.Content()
	mustShow(t, c, "Runs with api, but llm.api.url can't be used", "llm.api.url", "llm.api.model")
	radio := all[*widget.RadioGroup](c)[0]
	if radio.Selected != "api" {
		t.Fatalf("selected %q", radio.Selected)
	}
	radio.SetSelected("claude-code")
	f.mustHaveRun(t, "settings set llm.backend claude-code --json")

	var model *commitEntry
	for _, e := range all[*commitEntry](s.Content()) {
		if e.Text == "qwen3:8b" {
			model = e
		}
	}
	if model == nil {
		t.Fatal("no field for llm.api.model")
	}
	model.SetText("llama3.3")
	model.OnSubmitted(model.Text)
	f.mustHaveRun(t, "settings set llm.api.model llama3.3 --json")
	test.Tap(buttons(s.Content(), "Reset")[len(buttons(s.Content(), "Reset"))-1])
	f.mustHaveRun(t, "settings reset llm.api.model --json")
}

func TestABackendChosenShowsAtOnce(t *testing.T) {
	f := newFakeCLI(t, map[string]string{
		"setup --json":                     "@setup-first.json",
		"settings list --scope app --json": "@settings.json",
		"templates list --json":            "@templates.json",
	})
	a := &held{}
	s := NewSetup(f.CLI, window(t), a.async, func(string) {})
	s.Load()
	a.drain()
	all[*widget.RadioGroup](s.Content())[0].SetSelected("claude-code")
	if radio := all[*widget.RadioGroup](s.Content())[0]; radio.Selected != "claude-code" || !radio.Disabled() {
		t.Fatalf("while it's set: %q", radio.Selected)
	}
	f.mustHaveRun(t, "settings set llm.backend claude-code --json")
	a.drain()
	if n := f.count("settings list --scope app --json"); n != 2 {
		t.Errorf("the settings read %d times", n)
	}
}

func TestSetupReadAgainKeepsWhatShows(t *testing.T) {
	f := newFakeCLI(t, map[string]string{
		"setup --json":                          "@setup-claude-code.json",
		"settings list --scope app --json":      "@settings.json",
		"routines trust standup --check --json": "@trust.json",
		"routines trust digest --check --json":  "@trust.json",
	})
	a := &held{}
	s := NewSetup(f.CLI, window(t), a.async, func(string) {})
	s.Load()
	a.drain()
	turnOn := buttons(s.Content(), "Trust and Turn On")
	again := button(t, s.Content(), "Check Again")
	test.Tap(again)
	a.next()
	mustShow(t, s.Content(), "Servers")
	a.drain()
	if b := buttons(s.Content(), "Trust and Turn On"); len(b) != 2 || b[0] != turnOn[0] || button(t, s.Content(), "Check Again") != again {
		t.Fatal("drawn anew with nothing changed")
	}
	if n := f.count("routines trust standup --check --json"); n < 2 {
		t.Errorf("the review read %d times", n)
	}
}

func TestTemplatePicker(t *testing.T) {
	s, f, _ := newSetupFor(t, map[string]string{
		"setup --json":                     "@setup-first.json",
		"settings list --scope app --json": "@settings.json",
		"templates list --json":            "@templates.json",
	})
	mustNotShow(t, s.Content(), "Templates for any project are below")
	test.Tap(rowOf(t, s.Content(), "No routines installed yet"))
	f.mustHaveRun(t, "templates list --json")
	c := s.Content()
	mustShow(t, c, "Templates for any project are below", "standup", "Sends me a short standup note")
	mustNotShow(t, c, "Tells me what changed in the acme project")
	if !button(t, c, "Install Selected").Disabled() {
		t.Error("Install Selected is on with nothing chosen")
	}
	if len(buttons(c, "acme")) != 1 || len(buttons(c, "zeta")) != 1 {
		t.Fatal("no project chips")
	}
	test.Tap(button(t, c, "acme"))
	mustShow(t, s.Content(), "Tells me what changed in the acme project", "Showing templates for any project and for the projects picked.")
	mustNotShow(t, s.Content(), "Reminds me on Fridays")

	for _, check := range all[*widget.Check](s.Content()) {
		if check.Text == "" {
			test.Tap(check)
		}
	}
	mustShow(t, s.Content(), "team", "The team the note is for", "tone")
	for _, e := range all[*widget.Entry](s.Content()) {
		if e.PlaceHolder == "Required" {
			test.Type(e, "core")
		}
	}
	var tone *widget.Select
	for _, sel := range all[*widget.Select](s.Content()) {
		if sel.Selected == "Default (brief)" {
			tone = sel
		}
	}
	if tone == nil {
		t.Fatal("no picker for tone, with its default")
	}
	tone.SetSelected("detailed")
	test.Tap(button(t, s.Content(), "Install Selected"))
	f.mustHaveRun(t, "templates install projects/acme/digest --json",
		"templates install standup --set team=core --set tone=detailed --json")
}

func TestSignInsAndRoutinesToFix(t *testing.T) {
	s, f, opened := newSetupFor(t, map[string]string{
		"setup --json":                     "@setup-signin.json",
		"settings list --scope app --json": "@settings.json",
	})
	c := s.Content()
	mustShow(t, c, "Sign-ins", "1 of 3 signed in", "Routines to fix", "1 to fix",
		"First, set up chat", "chat needs an app of your own first.", "Open https://chat.example.com/apps and create an app.", "1.", "3.")
	var link bool
	for _, r := range all[*widget.RichText](c) {
		for _, seg := range r.Segments {
			if h, ok := seg.(*widget.HyperlinkSegment); ok && h.URL.String() == "https://chat.example.com/apps" {
				link = true
			}
		}
	}
	if !link {
		t.Error("the web address isn't a link")
	}
	signIns := buttons(c, "Sign In…")
	if len(signIns) != 2 || signIns[0].Disabled() || !signIns[1].Disabled() {
		t.Fatalf("Sign In buttons: %d, first off %v", len(signIns), len(signIns) > 0 && signIns[0].Disabled())
	}
	test.Tap(signIns[0])
	f.mustHaveRun(t, "auth login tracker --browser")
	var done *widget.Check
	for _, check := range all[*widget.Check](s.Content()) {
		if check.Text == "I've done this" {
			done = check
		}
	}
	test.Tap(done)
	test.Tap(buttons(s.Content(), "Sign In…")[1])
	f.mustHaveRun(t, "auth login chat --browser")

	test.Tap(button(t, s.Content(), "Enter API Key…"))
	f.mustHaveRun(t, "auth login api --browser")
	test.Tap(button(t, s.Content(), "Open broken…"))
	if !slices.Equal(*opened, []string{"broken"}) {
		t.Errorf("opened %v", *opened)
	}
}

func TestErrorsInTheCoresWords(t *testing.T) {
	s, _, _ := newSetupFor(t, map[string]string{
		"setup --json":                                 "@setup-claude-code.json",
		"routines trust standup --check --json":        "@trust.json",
		"routines trust digest --check --json":         "!digest's servers can't be reached: notify doesn't answer",
		"routines trust standup --yes --resume --json": "!standup can't be trusted: notify doesn't answer",
		"mcp connect --json":                           "!Claude Code isn't installed",
	})
	mustShow(t, s.Content(), "Claude Code isn't installed", "digest's servers can't be reached: notify doesn't answer")
	test.Tap(button(t, s.Content(), "Trust and Turn On"))
	mustShow(t, s.Content(), "standup can't be trusted: notify doesn't answer")

	broken, _, _ := newSetupFor(t, map[string]string{"setup --json": "!config.yaml: line 3: not a setting"})
	mustShow(t, broken.Content(), "Couldn't read setup", "config.yaml: line 3: not a setting")
}

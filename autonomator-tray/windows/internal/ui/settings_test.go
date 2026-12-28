package ui

import (
	"testing"
	"time"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

func newSettingsFor(t *testing.T, replies map[string]string) (*Settings, *fakeCLI) {
	t.Helper()
	f := newFakeCLI(t, replies)
	s := NewSettings(f.CLI, window(t), now, now, "Acme Autonomator")
	s.now = func() time.Time { return time.Date(2026, 11, 21, 12, 0, 0, 0, time.Local) }
	s.Load()
	return s, f
}

func TestSettingsControlsPerType(t *testing.T) {
	s, _ := newSettingsFor(t, map[string]string{"settings list --scope app --json": "@settings.json"})
	c := s.Content()
	mustShow(t, c, "llm", "history", "runs", "update", "memories", "budget", "3 settings",
		"backend", "What runs your automations.",
		"A model API with your key: Anthropic's, paid per token, or any OpenAI-compatible server, hosted or your own, such as Ollama or (through apfel) Apple Intelligence (llm.api.url)",
		"usage-limit", "only used with llm.backend claude-code", "retention-days", "failure-notifications")
	mustNotShow(t, c, "window-usd")
	test.Tap(rowOf(t, c, "budget"))
	mustShow(t, s.Content(), "window-usd", "weekly-usd")

}

func TestSettingsSetAndReset(t *testing.T) {
	s, f := newSettingsFor(t, map[string]string{
		"settings list --scope app --json":                        "@settings.json",
		"settings set --json -- memories.max-chars lots":          "!memories.max-chars: \"lots\" isn't a whole number",
		"settings set --json -- runs.failure-notifications false": `{"key":"runs.failure-notifications"}`,
	})
	all[*widget.Select](s.Content())[0].SetSelected("codex")
	f.mustHaveRun(t, "settings set --json -- llm.backend codex")
	for _, ch := range all[*widget.Check](s.Content()) {
		if ch.Checked {
			test.Tap(ch)
		}
	}
	f.mustHaveRun(t, "settings set --json -- runs.failure-notifications false")
	for _, e := range all[*commitEntry](s.Content()) {
		if e.Text == "4000" {
			e.SetText("lots")
			e.FocusLost()
		}
	}
	f.mustHaveRun(t, "settings set --json -- memories.max-chars lots")
	mustShow(t, s.Content(), `memories.max-chars: "lots" isn't a whole number`)
	test.Tap(button(t, s.Content(), "Reset"))
	f.mustHaveRun(t, "settings reset --json -- llm.backend")
}

func TestStartAtLogin(t *testing.T) {
	s, _ := newSettingsFor(t, map[string]string{
		"settings list --scope app --json": "@settings.json",
		"login-items status --json":        `{"installed":false,"enabled":false,"items":[]}`,
	})
	mustShow(t, s.Content(), "Start at login", "Available once the app is installed.")
	if toggle := loginToggle(t, s); !toggle.Disabled() {
		t.Error("Start at login is on before the app is installed")
	}
	s, f := newSettingsFor(t, map[string]string{
		"settings list --scope app --json": "@settings.json",
		"login-items status --json":        `{"installed":true,"enabled":false,"items":[]}`,
		"login-items enable --json":        `{"installed":true,"enabled":true,"items":[]}`,
	})
	mustShow(t, s.Content(), "Acme Autonomator starts when you log in.")
	test.Tap(loginToggle(t, s))
	f.mustHaveRun(t, "login-items enable --json")
	if !loginToggle(t, s).Checked {
		t.Error("not shown on")
	}
}

func loginToggle(t *testing.T, s *Settings) *widget.Check {
	t.Helper()
	for _, ch := range all[*widget.Check](s.Content()) {
		if ch.Text == "" && hasText(s.startAtLogin(), "Start at login") {
			return ch
		}
	}
	t.Fatal("no Start at login toggle")
	return nil
}

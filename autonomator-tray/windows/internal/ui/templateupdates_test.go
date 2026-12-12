package ui

import (
	"testing"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

func checks(u *TemplateUpdates) []*widget.Check { return all[*widget.Check](u.Content()) }

func TestTemplateUpdatesOverrideTheTickedSkipTheRest(t *testing.T) {
	f := newFakeCLI(t, map[string]string{
		"templates outdated --json":                   "@template-updates.json",
		"templates override standup open-meet --json": `{"overridden": [{"name": "calendar", "kind": "stream", "version": "1.1", "trusted": true}, {"name": "standup", "kind": "routine", "version": "1.3", "trusted": true}, {"name": "open-meet", "kind": "routine", "version": "1.1", "trusted": false}]}`,
		"templates skip digest --json":                `{"skipped": ["digest"]}`,
	})
	closed := 0
	u := NewTemplateUpdates(f.CLI, now, func() { closed++ })
	u.Load()
	test.Tap(checks(u)[0])
	test.Tap(checks(u)[2])
	test.Tap(button(t, u.Content(), "Override"))
	f.mustHaveRun(t, "templates override standup open-meet --json", "templates skip digest --json")
	mustShow(t, u.Content(), "Overridden with version 1.3, still trusted.", "Overridden with version 1.1, not trusted")
	if n := f.count("templates skip digest --json"); n != 1 {
		t.Errorf("skipped %d times", n)
	}
	test.Tap(button(t, u.Content(), "Done"))
	u.Closed()
	if closed != 1 || len(f.ran()) != 3 {
		t.Errorf("closed %d; ran %q", closed, f.ran())
	}
}

func TestTemplateUpdatesNotNowSkipsAll(t *testing.T) {
	skipAll := "templates skip standup digest open-meet calendar backup --json"
	f := newFakeCLI(t, map[string]string{"templates outdated --json": "@template-updates.json", skipAll: `{"skipped": []}`})
	closed := false
	u := NewTemplateUpdates(f.CLI, now, func() { closed = true })
	u.Load()
	test.Tap(checks(u)[0])
	test.Tap(button(t, u.Content(), "Not now"))
	f.mustHaveRun(t, skipAll)
	if !closed {
		t.Error("the screen didn't close")
	}

	f = newFakeCLI(t, map[string]string{"templates outdated --json": "@template-updates.json", skipAll: "!the installs file is locked"})
	closed = false
	u = NewTemplateUpdates(f.CLI, now, func() { closed = true })
	u.Load()
	test.Tap(button(t, u.Content(), "Not now"))
	mustShow(t, u.Content(), "Couldn't leave them as they are", "the installs file is locked")
	if closed {
		t.Error("closed after a failure")
	}
}

package ui

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

func TestManageUpdates(t *testing.T) {
	AppName = "Acme"
	t.Cleanup(func() { AppName = "" })
	f := newFakeCLI(t, map[string]string{
		"update notes --json":                      "@update-notes.json",
		"update --check --json":                    "@update-check.json",
		"update notes --json -- v3.0.0":            `{"tag": "v3.0.0", "notes": "- automatic updates", "url": "https://github.com/acme/app/releases/tag/v3.0.0"}`,
		"settings set --json -- update.auto false": `{"key": "update.auto", "value": false}`,
	})
	var push func([]byte)
	u := NewUpdates(f.CLI, func(_ context.Context, on func([]byte), _ ...string) func([]byte) {
		push = on
		return nil
	}, now, now)
	pushes := func(file string) {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("testdata", file))
		if err != nil {
			t.Fatal(err)
		}
		push(b)
	}
	u.now = noon
	u.Load()
	pushes("update-status.json")
	w := window(t)
	w.SetContent(u.Content())
	mustShow(t, u.Content(), "Install updates automatically", "v3.0.0 installs automatically after today 13:00", "Version 2.9.0",
		"What's new", "Faster", "v3.0.0 is available", "Last checked")
	if len(all[*widget.Hyperlink](u.Content())) == 0 {
		t.Error("no View on GitHub link")
	}
	toggle := all[*widget.Check](u.Content())
	if len(toggle) != 1 || !toggle[0].Checked {
		t.Fatalf("the toggle: %+v", toggle)
	}
	toggle[0].SetChecked(false)
	f.mustHaveRun(t, "settings set --json -- update.auto false")

	test.Tap(button(t, u.Content(), "Check for Updates"))
	f.mustHaveRun(t, "update --check --json", "update notes --json -- v3.0.0")
	mustShow(t, u.Content(), "An update is available", "Version 3.0.0", "automatic updates", "It downloads about 30 MB.")

	f2 := newFakeCLI(t, map[string]string{
		"update --detach --json": `{"current": "2.9.0", "latest": "v3.0.0", "updateAvailable": true, "inProgress": true, "started": true}`,
	})
	u.cli = f2.CLI
	test.Tap(button(t, u.Content(), "Install Now"))
	f2.mustHaveRun(t, "update --detach --json")
	pushes("update-installing.json")
	mustShow(t, u.Content(), "Updating to v3.0.0", "Checking it's genuine", "shasum: OK", "You can close this window")
	if b := button(t, u.Content(), "Check for Updates"); !b.Disabled() {
		t.Error("Check for Updates can be pressed while it installs")
	}
	pushes("update-failed.json")
	mustShow(t, u.Content(), "The update failed: the checksum doesn't match", "Log: /home/me/.config/acme/update.log")
}

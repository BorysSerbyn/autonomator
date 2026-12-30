package appwindow

import (
	"context"

	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"fyne.io/fyne/v2/test"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/tray"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/windows/internal/shell"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/windows/internal/ui"
)

func TestTheArgumentNamesAWindow(t *testing.T) {
	for _, c := range []struct {
		arg  string
		want tray.Window
		ok   bool
	}{
		{`{"kind":"setup"}`, tray.Window{Kind: tray.SetupWindow}, true},
		{`{"kind":"automation","name":"standup","run":"r-42"}`, tray.Window{Kind: tray.AutomationWindow, Name: "standup", Run: "r-42"}, true},
		{`{"kind":"automation","name":"open-meet","review":true}`, tray.Window{Kind: tray.AutomationWindow, Name: "open-meet", Review: true}, true},
		{`{"kind":"template-updates"}`, tray.Window{Kind: tray.TemplateUpdatesWindow}, true},
		{`{"kind":"page","name":"today"}`, tray.Window{Kind: tray.PageWindow, Name: "today"}, true},
		{`{"kind":"page"}`, tray.Window{}, false},
		{`{"kind":"automation"}`, tray.Window{}, false},
		{`{"kind":"settings","name":"x"}`, tray.Window{}, false},
		{`{"kind":"nope"}`, tray.Window{}, false},
		{`["setup"]`, tray.Window{}, false},
		{"quit", tray.Window{}, false},
		{"", tray.Window{}, false},
	} {
		got, err := window([]string{c.arg})
		if (err == nil) != c.ok || (c.ok && !reflect.DeepEqual(got, c.want)) {
			t.Errorf("%s: %+v %v", c.arg, got, err)
		}
		if w, ok := asked(c.arg); ok != c.ok || (ok && !reflect.DeepEqual(w, c.want)) {
			t.Errorf("asked %s: %+v", c.arg, w)
		}
	}
}

func TestAReasonAboutAStreamOpensItsWindow(t *testing.T) {
	line := `{"schemaVersion":5,"validUntil":"2026-11-17T08:06:00Z","nodes":[{"key":"core","name":"Acme",` +
		`"status":{"health":"error","idling":true},"target":{"action":"show-app"},` +
		`"problemsBelow":[{"action":"show-stream","stream":"home-key","health":"error","text":"home-key is failing: can't listen (home-joke and say-hi listen to it)","node":"stream:home-key"}]}]}`
	s := cli.ParseStatus([]byte(line))
	menu := tray.Menu("Acme", "1.0", s, nil, nil, time.Date(2026, 11, 17, 8, 5, 30, 0, time.UTC), false, tray.MenuItem{})
	reason := menu[1]
	if reason.Text != "home-key is failing: can't listen (home-joke and say-hi listen to it)" || reason.Action.Kind != tray.ShowWindow {
		t.Fatalf("the reason: %+v", reason)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, tray.WindowsApp), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	display := func(k string) string {
		if k == "DISPLAY" {
			return ":0"
		}
		return ""
	}
	argv, _ := tray.WindowsCommand(display, filepath.Join(dir, "acme-auto"), reason.Action.Window)
	if len(argv) < 2 {
		t.Fatalf("not the windows app: %q", argv)
	}
	which, err := window(argv[1:])
	if err != nil || !reflect.DeepEqual(which, tray.Window{Kind: tray.StreamWindow, Name: "home-key"}) {
		t.Fatalf("%q: %+v %v", argv[1:], which, err)
	}
	w := test.NewTempApp(t).NewWindow("Acme")
	sh := shell.New(cli.CLI{Path: "/nonexistent", Command: "acme-auto"}, w, func(work func() func()) { work()() }, func(time.Duration, func()) {}, func(context.Context, func([]byte), ...string) func([]byte) { return nil }, "Acme", nil)
	sh.Show(which)
	if _, ok := sh.Shown().(*ui.Stream); !ok || w.Title() != "home-key — Acme" || sh.State().Section().Kind != tray.AutomationsWindow {
		t.Fatalf("showing %T titled %q", sh.Shown(), w.Title())
	}
}

func TestTheWindowsCarryTheAppsOwnIcon(t *testing.T) {
	dir := t.TempDir()
	png := []byte("\x89PNG\r\n\x1a\nthe app's logo")
	if err := os.WriteFile(filepath.Join(dir, "app.png"), png, 0o600); err != nil {
		t.Fatal(err)
	}
	if icon := appIcon(dir); icon == nil || !bytes.Equal(icon.Content(), png) {
		t.Fatalf("the icon isn't the app's: %v", icon)
	}
	if icon := appIcon(t.TempDir()); icon != nil {
		t.Fatalf("an icon from nowhere: %v", icon)
	}
}

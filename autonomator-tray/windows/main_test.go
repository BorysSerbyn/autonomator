package main

import (
	"bytes"
	"encoding/json"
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

func TestTheArgumentsNameAWindow(t *testing.T) {
	for _, c := range []struct {
		args []string
		want tray.Window
		ok   bool
	}{
		{[]string{"setup"}, tray.Window{Kind: tray.SetupWindow}, true},
		{[]string{"automation", "standup"}, tray.Window{Kind: tray.AutomationWindow, Name: "standup"}, true},
		{[]string{"automation", "standup", "run", "r-42"}, tray.Window{Kind: tray.AutomationWindow, Name: "standup", Run: "r-42"}, true},
		{[]string{"automation", "open-meet", "gaps"}, tray.Window{Kind: tray.AutomationWindow, Name: "open-meet", Gaps: true}, true},
		{[]string{"automation", "standup", "run"}, tray.Window{}, false},
		{[]string{"automation", "open-meet"}, tray.Window{Kind: tray.AutomationWindow, Name: "open-meet"}, true},
		{[]string{"automation", "open-meet", "review"}, tray.Window{Kind: tray.AutomationWindow, Name: "open-meet", Review: true}, true},
		{[]string{"automations"}, tray.Window{Kind: tray.AutomationsWindow}, true},
		{[]string{"stream", "cal", "review"}, tray.Window{}, false},
		{[]string{"template-updates"}, tray.Window{Kind: tray.TemplateUpdatesWindow}, true},
		{[]string{"nope"}, tray.Window{}, false},
		{nil, tray.Window{}, false},
	} {
		got, err := window(c.args)
		if (err == nil) != c.ok || (c.ok && !reflect.DeepEqual(got, c.want)) {
			t.Errorf("%q: %+v %v", c.args, got, err)
		}
	}
}

func TestAnOlderStartHandsItsScreenToTheWindow(t *testing.T) {
	for _, args := range [][]string{
		{"setup"}, {"automation", "my report"}, {"automation", "open-meet", "review"}, {"automation", "standup", "run", "r-42"}, {"automation", "standup", "gaps"},
	} {
		b, _ := json.Marshal(args)
		want, _ := window(args)
		if got, ok := asked(string(b)); !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %+v", args, got)
		}
	}
	for _, line := range []string{"raise", "review", "quit", `["nope"]`, ""} {
		if _, ok := asked(line); ok {
			t.Errorf("%q asked for a screen", line)
		}
	}
}

func TestAReasonAboutAStreamOpensItsWindow(t *testing.T) {
	line := `{"schemaVersion":3,"updatedAt":"2026-11-17T08:05:00Z","validUntil":"2026-11-17T08:06:00Z","health":"error",` +
		`"busy":false,"routines":[{"name":"home-joke","stream":"home-key","enabled":true,"health":"error"},{"name":"say-hi","stream":"home-key","enabled":true,"health":"error"}],` +
		`"reasons":[{"action":"show-stream","stream":"home-key","health":"error","text":"home-key is failing: can't listen (home-joke and say-hi listen to it)"}]}`
	s := cli.ParseStatus([]byte(line))
	menu := tray.Menu("Acme", "1.0", s, time.Date(2026, 11, 17, 8, 5, 30, 0, time.UTC), false, tray.MenuItem{}, nil)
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
	argv := tray.WindowsCommand(display, filepath.Join(dir, "acme-auto"), reason.Action.Window)
	if len(argv) < 2 {
		t.Fatalf("not the windows app: %q", argv)
	}
	which, err := window(argv[1:])
	if err != nil || !reflect.DeepEqual(which, tray.Window{Kind: tray.StreamWindow, Name: "home-key"}) {
		t.Fatalf("%q: %+v %v", argv[1:], which, err)
	}
	w := test.NewTempApp(t).NewWindow("Acme")
	sh := shell.New(cli.CLI{Path: "/nonexistent", Command: "acme-auto"}, w, func(work func() func()) { work()() }, "Acme")
	sh.Show(which)
	if _, ok := sh.Shown().(*ui.Stream); !ok || w.Title() != "home-key — Acme" || sh.State().Section() != tray.AutomationsWindow {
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

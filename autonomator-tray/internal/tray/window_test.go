package tray

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func windowsApp(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	if body != "" {
		if err := os.WriteFile(filepath.Join(dir, WindowsApp), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, "acme-auto")
}

func display(k string) string {
	if k == "DISPLAY" {
		return ":0"
	}
	return ""
}

func TestWindowsOpenInTheWindowsAppWhereItHasThem(t *testing.T) {
	cliPath := windowsApp(t, "exit 0\n")
	app := filepath.Join(filepath.Dir(cliPath), WindowsApp)
	wayland := func(k string) string {
		if k == "WAYLAND_DISPLAY" {
			return "wayland-0"
		}
		return ""
	}
	for _, c := range []struct {
		name   string
		getenv func(string) string
		cli    string
		w      Window
		want   []string
	}{
		{"setup", display, cliPath, Window{Kind: SetupWindow}, []string{app, `{"kind":"setup"}`}},
		{"settings on Wayland", wayland, cliPath, Window{Kind: SettingsWindow}, []string{app, `{"kind":"settings"}`}},
		{"a routine", display, cliPath, Window{Kind: AutomationWindow, Name: "standup"}, []string{app, `{"kind":"automation","name":"standup"}`}},
		{"a routine's review", display, cliPath, Window{Kind: AutomationWindow, Name: "open-meet", Review: true}, []string{app, `{"kind":"automation","name":"open-meet","review":true}`}},
		{"a routine's run", display, cliPath, Window{Kind: AutomationWindow, Name: "standup", Run: "r-1"}, []string{app, `{"kind":"automation","name":"standup","run":"r-1"}`}},
		{"a routine's gaps", display, cliPath, Window{Kind: AutomationWindow, Name: "standup", Gaps: true}, []string{app, `{"kind":"automation","name":"standup","gaps":true}`}},
		{"no display", func(string) string { return "" }, cliPath, Window{Kind: SetupWindow}, nil},
		{"no windows app", display, windowsApp(t, ""), Window{Kind: SetupWindow}, nil},
	} {
		if got, _ := WindowsCommand(c.getenv, c.cli, c.w); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestAWindowThatCantOpenSaysWhy(t *testing.T) {
	for _, c := range []struct {
		name   string
		body   string
		failed bool
	}{
		{"fails", "echo 'no display' >&2; exit 1\n", true},
		{"handed over", "exit 0\n", false},
	} {
		failed := make(chan error, 1)
		if err := openWindow(display, windowsApp(t, c.body), Window{Kind: SetupWindow}, func(err error) { failed <- err }); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		select {
		case err := <-failed:
			if !c.failed || !strings.Contains(err.Error(), "no display") {
				t.Errorf("%s: %v", c.name, err)
			}
		case <-time.After(wait(c.failed)):
			if c.failed {
				t.Errorf("%s: no failure said", c.name)
			}
		}
	}
	err := openWindow(display, windowsApp(t, ""), Window{Kind: SettingsWindow}, func(error) { t.Error("failed late") })
	if err == nil || !strings.Contains(err.Error(), "no window app at ") {
		t.Errorf("no windows app: %v", err)
	}
	if err := openWindow(func(string) string { return "" }, windowsApp(t, "exit 0\n"), Window{Kind: SetupWindow}, nil); err == nil {
		t.Error("opened without a display")
	}
}

func wait(long bool) time.Duration {
	if long {
		return 10 * time.Second
	}
	return 200 * time.Millisecond
}

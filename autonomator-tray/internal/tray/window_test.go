package tray

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestTheTerminalFallbackOrder(t *testing.T) {
	command := []string{"/opt/acme/bin/acme-auto", "setup"}
	shell := []string{"sh", "-c", keepOpen, "/opt/acme/bin/acme-auto", "setup"}
	for _, c := range []struct {
		name      string
		terminal  string
		installed []string
		want      []string
	}{
		{"$TERMINAL first", "alacritty --class x", []string{"alacritty", "xterm"}, append([]string{"alacritty", "--class", "x", "-e"}, shell...)},
		{"$TERMINAL whose -e takes one string", "/usr/bin/xfce4-terminal", []string{"/usr/bin/xfce4-terminal"}, append([]string{"/usr/bin/xfce4-terminal", "-x"}, shell...)},
		{"xdg-terminal-exec", "", []string{"xterm", "x-terminal-emulator", "xdg-terminal-exec"}, append([]string{"xdg-terminal-exec"}, shell...)},
		{"gnome-terminal", "", []string{"xterm", "konsole", "gnome-terminal"}, append([]string{"gnome-terminal", "--"}, shell...)},
		{"xterm", "", []string{"xterm"}, append([]string{"xterm", "-e"}, shell...)},
	} {
		installed := map[string]bool{}
		for _, n := range c.installed {
			installed[n] = true
		}
		getenv := func(k string) string {
			if k == "TERMINAL" {
				return c.terminal
			}
			return ""
		}
		lookPath := func(n string) (string, error) {
			if installed[n] {
				return "/usr/bin/" + n, nil
			}
			return "", errors.New("not found")
		}
		got, err := TerminalCommand(getenv, lookPath, command)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %q %v\nwant %q", c.name, got, err, c.want)
		}
	}
	none := func(string) (string, error) { return "", errors.New("not found") }
	if _, err := TerminalCommand(func(string) string { return "" }, none, command); !errors.Is(err, ErrNoTerminal) {
		t.Errorf("no terminal: %v", err)
	}
}

func TestWindowsAreTheirCommands(t *testing.T) {
	for w, want := range map[Window][]string{
		{Kind: SetupWindow}:                                    {"setup"},
		{Kind: RoutineWindow, Name: "my_report"}:               {"routines", "show", "my_report"},
		{Kind: RoutineWindow, Name: "my_report", Review: true}: {"routines", "trust", "my_report", "--resume"},
		{Kind: StreamWindow, Name: "cal"}:                      {"streams", "show", "cal"},
		{Kind: UpdatesWindow}:                                  {"update", "--ask"},
		{Kind: RoutineWindow, Name: "my_report", Run: "r-1"}:   {"runs", "show", "r-1"},
		{Kind: HooksWindow}:                                    {"hooks", "list"},
		{Kind: HookWindow, Name: "open-meet"}:                  {"hooks", "show", "open-meet"},
		{Kind: HookWindow, Name: "open-meet", Review: true}:    {"hooks", "trust", "open-meet", "--resume"},
	} {
		if got := w.Command(); !reflect.DeepEqual(got, want) {
			t.Errorf("%+v: %q", w, got)
		}
	}
}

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
		{"setup", display, cliPath, Window{Kind: SetupWindow}, []string{app, "setup"}},
		{"settings on Wayland", wayland, cliPath, Window{Kind: SettingsWindow}, []string{app, "settings"}},
		{"a routine", display, cliPath, Window{Kind: RoutineWindow, Name: "standup"}, []string{app, "routine", "standup"}},
		{"a routine's review", display, cliPath, Window{Kind: RoutineWindow, Name: "open-meet", Review: true}, []string{app, "routine", "open-meet", "review"}},
		{"a routine's run", display, cliPath, Window{Kind: RoutineWindow, Name: "standup", Run: "r-1"}, []string{app, "routine", "standup", "run", "r-1"}},
		{"a hook's review", display, cliPath, Window{Kind: HookWindow, Name: "open-meet", Review: true}, []string{app, "hook", "open-meet", "review"}},
		{"a routine's gaps", display, cliPath, Window{Kind: RoutineWindow, Name: "standup", Gaps: true}, []string{app, "routine", "standup", "gaps"}},
		{"no display", func(string) string { return "" }, cliPath, Window{Kind: SetupWindow}, nil},
		{"no windows app", display, windowsApp(t, ""), Window{Kind: SetupWindow}, nil},
	} {
		if got := WindowsCommand(c.getenv, c.cli, c.w); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestAWindowsAppThatFailsFallsBackToTheTerminal(t *testing.T) {
	for _, c := range []struct {
		name     string
		body     string
		terminal bool
	}{
		{"fails", "echo 'no display' >&2; exit 1\n", true},
		{"handed over", "exit 0\n", false},
	} {
		cliPath := windowsApp(t, c.body)
		opened := make(chan struct{}, 1)
		err := openWindow(display, cliPath, Window{Kind: SetupWindow}, func() error {
			opened <- struct{}{}
			return nil
		})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		select {
		case <-opened:
			if !c.terminal {
				t.Errorf("%s: opened in the terminal", c.name)
			}
		case <-time.After(wait(c.terminal)):
			if c.terminal {
				t.Errorf("%s: not opened in the terminal", c.name)
			}
		}
	}
	called := false
	if err := openWindow(display, windowsApp(t, ""), Window{Kind: SettingsWindow}, func() error { called = true; return ErrNoTerminal }); !errors.Is(err, ErrNoTerminal) || !called {
		t.Errorf("no windows app: %v %v", err, called)
	}
}

func wait(long bool) time.Duration {
	if long {
		return 10 * time.Second
	}
	return 200 * time.Millisecond
}

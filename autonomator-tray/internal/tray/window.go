package tray

import (
	"bytes"
	"errors"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/app"
)

type WindowKind string

const (
	SetupWindow           WindowKind = "setup"
	SettingsWindow        WindowKind = "settings"
	RoutinesWindow        WindowKind = "routines"
	RoutineWindow         WindowKind = "routine"
	HooksWindow           WindowKind = "hooks"
	NotificationsWindow   WindowKind = "notifications"
	HookWindow            WindowKind = "hook"
	StreamWindow          WindowKind = "stream"
	UpdatesWindow         WindowKind = "updates"
	TemplateUpdatesWindow WindowKind = "template-updates"
)

type Window struct {
	Kind   WindowKind
	Name   string
	Review bool
	Run    string
	Gaps   bool
}

var screens = map[WindowKind][]string{
	SetupWindow:           {"setup"},
	SettingsWindow:        {"settings", "list", "--scope", "app"},
	RoutinesWindow:        {"routines", "list"},
	HooksWindow:           {"hooks", "list"},
	NotificationsWindow:   {"notifications", "list"},
	UpdatesWindow:         {"update", "--ask"},
	TemplateUpdatesWindow: {"templates", "outdated"},
}

func (w Window) Command() []string {
	switch {
	case w.Run != "":
		return []string{"runs", "show", w.Run}
	case w.Review:
		return []string{string(w.Kind) + "s", "trust", w.Name, "--resume"}
	case w.Name != "":
		return []string{string(w.Kind) + "s", "show", w.Name}
	}
	return screens[w.Kind]
}

func (w Window) Args() []string {
	args := []string{string(w.Kind)}
	if w.Name == "" {
		return args
	}
	args = append(args, w.Name)
	switch {
	case w.Gaps:
		return append(args, "gaps")
	case w.Run != "":
		return append(args, "run", w.Run)
	case w.Review:
		return append(args, "review")
	}
	return args
}

const WindowsApp = "autonomator-windows"

var StartGrace = 3 * time.Second

func OpenWindow(cliPath string, w Window) error {
	return openWindow(os.Getenv, cliPath, w, func() error { return openInTerminal(cliPath, w) })
}

func openWindow(getenv func(string) string, cliPath string, w Window, terminal func() error) error {
	argv := WindowsCommand(getenv, cliPath, w)
	if argv == nil {
		return terminal()
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	var stderr bytes.Buffer
	toLog := childStderr()
	if toLog != nil {
		cmd.Stderr = toLog
	} else {
		cmd.Stderr = &limitedWriter{w: &stderr, left: 4096}
	}
	detach(cmd)
	if err := cmd.Start(); err != nil {
		log.Printf("the %s window couldn't start (%v); opening it in a terminal", w.Kind, err)
		return terminal()
	}
	started := time.Now()
	go func() {
		err := cmd.Wait()
		if err == nil || time.Since(started) > StartGrace {
			return
		}
		said := "what it said is above"
		if toLog == nil {
			said = strings.TrimSpace(stderr.String())
		}
		log.Printf("the %s window didn't open (%v: %s); opening it in a terminal", w.Kind, err, said)
		if err := terminal(); err != nil {
			log.Printf("the %s window: %v", w.Kind, err)
		}
	}()
	return nil
}

func WindowsCommand(getenv func(string) string, cliPath string, w Window) []string {
	if why := noDisplay(getenv); why != "" {
		log.Printf("the %s window: %s; opening it in a terminal", w.Kind, why)
		return nil
	}
	exe := filepath.Join(filepath.Dir(cliPath), WindowsApp+app.ExeSuffix)
	if st, err := os.Stat(exe); err != nil || !app.Runnable(exe, st) {
		log.Printf("the %s window: no windows app at %s; opening it in a terminal", w.Kind, exe)
		return nil
	}
	return append([]string{exe}, w.Args()...)
}

func openInTerminal(cliPath string, w Window) error {
	cmd, err := terminal(append([]string{cliPath}, w.Command()...))
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

type limitedWriter struct {
	w    io.Writer
	left int
	mu   sync.Mutex
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	keep := p[:min(len(p), l.left)]
	l.left -= len(keep)
	_, _ = l.w.Write(keep)
	return len(p), nil
}

const keepOpen = `"$0" "$@"; printf '\nPress Enter to close. '; read -r _`

var ErrNoTerminal = errors.New("no terminal found: set $TERMINAL, or install one (gnome-terminal, ptyxis, konsole, xterm)")

var terminals = []struct{ name, flag string }{
	{"xdg-terminal-exec", ""}, {"x-terminal-emulator", "-e"}, {"ptyxis", "--"}, {"kgx", "--"},
	{"gnome-terminal", "--"}, {"konsole", "-e"}, {"xfce4-terminal", "-x"}, {"xterm", "-e"},
}

var terminalFlags = map[string][]string{
	"xdg-terminal-exec": nil, "kitty": nil, "foot": nil, "wezterm": {"start", "--"},
	"gnome-terminal": {"--"}, "ptyxis": {"--"}, "kgx": {"--"}, "tilix": {"--"},
	"xfce4-terminal": {"-x"}, "mate-terminal": {"-x"}, "terminator": {"-x"},
}

func TerminalCommand(getenv func(string) string, lookPath func(string) (string, error), command []string) ([]string, error) {
	shell := append([]string{"sh", "-c", keepOpen}, command...)
	if t := strings.Fields(getenv("TERMINAL")); len(t) > 0 {
		if _, err := lookPath(t[0]); err == nil {
			flag, known := terminalFlags[filepath.Base(t[0])]
			if !known {
				flag = []string{"-e"}
			}
			return append(append(t, flag...), shell...), nil
		}
	}
	for _, t := range terminals {
		if _, err := lookPath(t.name); err == nil {
			argv := []string{t.name}
			if t.flag != "" {
				argv = append(argv, t.flag)
			}
			return append(argv, shell...), nil
		}
	}
	return nil, ErrNoTerminal
}

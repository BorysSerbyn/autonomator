package tray

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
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
	AutomationsWindow     WindowKind = "automations"
	AutomationWindow      WindowKind = "automation"
	NotificationsWindow   WindowKind = "notifications"
	StreamWindow          WindowKind = "stream"
	UpdatesWindow         WindowKind = "updates"
	TemplateUpdatesWindow WindowKind = "template-updates"
	GraphWindow           WindowKind = "graph"
	PageWindow            WindowKind = "page"
)

type Window struct {
	Kind    WindowKind `json:"kind"`
	Name    string     `json:"name,omitempty"`
	Review  bool       `json:"review,omitempty"`
	Run     string     `json:"run,omitempty"`
	Gaps    bool       `json:"gaps,omitempty"`
	Remotes bool       `json:"remotes,omitempty"`
}

const WindowsApp = "autonomator-windows"

var StartGrace = 3 * time.Second

func OpenWindow(cliPath string, w Window, failed func(error)) error {
	return openWindow(os.Getenv, cliPath, w, failed)
}

func openWindow(getenv func(string) string, cliPath string, w Window, failed func(error)) error {
	argv, err := WindowsCommand(getenv, cliPath, w)
	if err != nil {
		return err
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
		return fmt.Errorf("the window app couldn't start: %w", err)
	}
	started := time.Now()
	go func() {
		err := cmd.Wait()
		if err == nil || time.Since(started) > StartGrace {
			return
		}
		said := "what it said is in the log"
		if toLog == nil {
			said = strings.TrimSpace(stderr.String())
		}
		log.Printf("the %s window didn't open (%v: %s)", w.Kind, err, said)
		failed(fmt.Errorf("the window app stopped as it started (%v: %s)", err, said))
	}()
	return nil
}

func WindowsCommand(getenv func(string) string, cliPath string, w Window) ([]string, error) {
	if why := noDisplay(getenv); why != "" {
		return nil, errors.New(why)
	}
	exe := filepath.Join(filepath.Dir(cliPath), WindowsApp+app.ExeSuffix)
	if st, err := os.Stat(exe); err != nil || !app.Runnable(exe, st) {
		return nil, fmt.Errorf("no window app at %s", exe)
	}
	b, _ := json.Marshal(w)
	return []string{exe, string(b)}, nil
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

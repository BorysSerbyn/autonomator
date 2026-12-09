package browser

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"time"
)

var openWait = 5 * time.Second

var Open = xdgOpen

func xdgOpen(target string) error {
	cmd := exec.Command("xdg-open", target)
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("xdg-open: %w", err)
		}
		return nil
	case <-time.After(openWait):
		return nil
	}
}

var Reveal = func(path string) error { return xdgOpen(filepath.Dir(path)) }

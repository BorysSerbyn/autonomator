package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

type daemon struct {
	build   build
	home    string
	process *exec.Cmd
}

func (d *daemon) path(parts ...string) string {
	return filepath.Join(append([]string{d.home}, parts...)...)
}

func (d *daemon) config() string { return d.path("cfg", "config.yaml") }

func (d *daemon) command(args ...string) *exec.Cmd {
	cmd := exec.Command(d.build.binary, append([]string{"--config", d.config()}, args...)...)
	cmd.Dir = d.home
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + d.home,
		"TMPDIR=" + d.path("tmp"),
		"XDG_CONFIG_HOME=" + d.path(".config"),
		"XDG_DATA_HOME=" + d.path(".local", "share"),
		"XDG_STATE_HOME=" + d.path(".local", "state"),
		"XDG_CACHE_HOME=" + d.path(".cache"),
	}
	return cmd
}

func (d *daemon) run(args ...string) error {
	out, err := d.command(args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %w\n%s", d.build.name, strings.Join(args, " "), err, out)
	}
	return nil
}

func (d *daemon) start() error {
	log, err := os.Create(d.path("daemon.log"))
	if err != nil {
		return err
	}
	d.process = d.command("daemon")
	d.process.Stdout, d.process.Stderr = log, log
	if err := d.process.Start(); err != nil {
		return err
	}
	for range 150 {
		if d.command("status").Run() == nil {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return fmt.Errorf("%s: the daemon didn't answer within 30 s (%s)", d.build.name, d.path("daemon.log"))
}

func (d *daemon) stop() {
	if d.process == nil || d.process.Process == nil {
		return
	}
	_ = d.process.Process.Signal(syscall.SIGTERM)
	done := make(chan struct{})
	go func() { _ = d.process.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		_ = d.process.Process.Kill()
		<-done
	}
}

func (d *daemon) usage() (usage, error) {
	u, err := readUsage(d.process.Process.Pid)
	if err != nil {
		log, _ := os.ReadFile(d.path("daemon.log"))
		lines := strings.Split(strings.TrimSpace(string(log)), "\n")
		return u, fmt.Errorf("a %s daemon is gone (%w); its log ends:\n%s", d.build.name, err, strings.Join(lines[max(0, len(lines)-20):], "\n"))
	}
	return u, nil
}

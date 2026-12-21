package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type daemon struct {
	build     string
	binary    string
	home      string
	process   *exec.Cmd
	idle      window
	load      window
	readTimes map[string][]float64
}

func (d *daemon) path(parts ...string) string {
	return filepath.Join(append([]string{d.home}, parts...)...)
}

func (d *daemon) config() string { return d.path("cfg", "config.yaml") }

func (d *daemon) command(args ...string) *exec.Cmd {
	cmd := exec.Command(d.binary, append([]string{"--config", d.config()}, args...)...)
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
		return fmt.Errorf("%s %s: %w\n%s", d.build, strings.Join(args, " "), err, out)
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
	return fmt.Errorf("a %s daemon didn't answer within 30 s", d.build)
}

func (d *daemon) healthy() error {
	out, err := d.command("status", "--json").Output()
	if err != nil {
		return fmt.Errorf("a %s daemon's status: %w", d.build, err)
	}
	type judged struct{ Health, Summary string }
	var status struct {
		judged
		Nodes []struct {
			Status  judged
			Summary string
		}
	}
	if err := json.Unmarshal(out, &status); err != nil {
		return fmt.Errorf("a %s daemon's status: %w", d.build, err)
	}
	head := status.judged
	if head.Health == "" && len(status.Nodes) > 0 {
		head = judged{Health: status.Nodes[0].Status.Health, Summary: status.Nodes[0].Summary}
	}
	if head.Health != "ok" {
		return fmt.Errorf("a %s daemon isn't healthy, so what it costs isn't what a healthy one does: %s: %s", d.build, head.Health, head.Summary)
	}
	return nil
}

func allHealthy(daemons []*daemon) error {
	for _, d := range daemons {
		if err := d.healthy(); err != nil {
			return err
		}
	}
	return nil
}

func (d *daemon) usage() (usage, error) {
	u, err := readUsage(d.process.Process.Pid)
	if err != nil {
		log, _ := os.ReadFile(d.path("daemon.log"))
		lines := strings.Split(strings.TrimSpace(string(log)), "\n")
		return u, fmt.Errorf("a %s daemon is gone (%w); its log ends:\n%s", d.build, err, strings.Join(lines[max(0, len(lines)-20):], "\n"))
	}
	return u, nil
}

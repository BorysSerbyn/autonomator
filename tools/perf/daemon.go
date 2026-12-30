package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

type daemon struct {
	build    string
	number   int
	name     string
	binary   string
	home     string
	lists    string
	process  *exec.Cmd
	frontend frontend
	boots    []boot
	parts    []part
}

type boot struct{ milliseconds, cpuSeconds float64 }

const (
	timedBoots  = 8
	bootWork    = 500 * time.Millisecond
	bootTimeout = 30 * time.Second
)

func each(daemons []*daemon, do func(*daemon) error) error {
	errs := make([]error, len(daemons))
	var wg sync.WaitGroup
	for i, d := range daemons {
		wg.Go(func() { errs[i] = do(d) })
	}
	wg.Wait()
	return errors.Join(errs...)
}

func (d *daemon) path(parts ...string) string {
	return filepath.Join(append([]string{d.home}, parts...)...)
}

func (d *daemon) config() string { return d.path("cfg", "config.yaml") }

func (d *daemon) prompts() string { return d.path("cfg", "automations", "prompts") }

func (d *daemon) command(args ...string) *exec.Cmd {
	cmd := exec.Command(d.binary, append([]string{"--config", d.config()}, args...)...)
	cmd.Dir = d.home
	cmd.Env = []string{
		"PATH=" + d.path("bin") + ":" + os.Getenv("PATH"),
		"HOME=" + d.home,
		"TMPDIR=" + d.path("tmp"),
		"XDG_CONFIG_HOME=" + d.path(".config"),
		"XDG_DATA_HOME=" + d.path(".local", "share"),
		"XDG_STATE_HOME=" + d.path(".local", "state"),
		"XDG_CACHE_HOME=" + d.path(".cache"),
	}
	return cmd
}

func (d *daemon) ask(args ...string) ([]byte, error) {
	command := d.command(args...)
	var complaints bytes.Buffer
	command.Stderr = &complaints
	out, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w\n%s", d.name, strings.Join(args, " "), err, complaints.String())
	}
	return out, nil
}

func (d *daemon) run(args ...string) error {
	_, err := d.ask(args...)
	return err
}

func (d *daemon) start(routinesInstalled int) error {
	log, err := os.OpenFile(d.path("daemon.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	d.process = d.command("daemon")
	d.process.Stdout, d.process.Stderr = log, log
	if err := d.process.Start(); err != nil {
		return err
	}
	for started := time.Now(); time.Since(started) < bootTimeout; time.Sleep(time.Millisecond) {
		if _, err := os.Stat(d.path("cfg", "daemon.sock")); err != nil {
			continue
		}
		if nodes, err := d.status(); err == nil && len(nodes) > 1 && routinesIn(nodes) == routinesInstalled {
			return nil
		}
	}
	return fmt.Errorf("%s didn't answer with everything installed within %s", d.name, bootTimeout)
}

func (d *daemon) stop() error {
	if err := d.process.Process.Signal(syscall.SIGTERM); err != nil {
		return err
	}
	return d.process.Wait()
}

func timeBoots(daemons []*daemon) error {
	inTurn := slices.SortedStableFunc(slices.Values(daemons), func(a, b *daemon) int { return a.number - b.number })
	for range timedBoots {
		for _, d := range inTurn {
			if err := d.stop(); err != nil {
				return fmt.Errorf("stopping %s: %w", d.name, err)
			}
			started := time.Now()
			if err := d.start(promptRoutines); err != nil {
				return err
			}
			answered := time.Since(started)
			time.Sleep(bootWork)
			u, err := d.usage()
			if err != nil {
				return err
			}
			d.boots = append(d.boots, boot{float64(answered.Microseconds()) / 1000, u.cpuSeconds})
		}
	}
	return nil
}

func (d *daemon) eachBoot(value func(boot) float64) []float64 {
	values := make([]float64, len(d.boots))
	for i, b := range d.boots {
		values[i] = value(b)
	}
	return values
}

type statusNode struct {
	Key     string
	Status  struct{ Health string }
	Summary string
}

func (d *daemon) status() ([]statusNode, error) {
	out, err := d.ask("status", "--json")
	if err != nil {
		return nil, err
	}
	var status struct{ Nodes []statusNode }
	if err := json.Unmarshal(out, &status); err != nil {
		return nil, fmt.Errorf("the status of %s: %w", d.name, err)
	}
	return status.Nodes, nil
}

func routinesIn(nodes []statusNode) int {
	count := 0
	for _, n := range nodes {
		if strings.HasPrefix(n.Key, "automation:"+routineName) {
			count++
		}
	}
	return count
}

func (d *daemon) healthy() error {
	nodes, err := d.status()
	if err != nil {
		return err
	}
	if head := nodes[0]; head.Status.Health != "ok" {
		return fmt.Errorf("%s isn't healthy, so what it costs isn't what a healthy one does: %s: %s", d.name, head.Status.Health, head.Summary)
	}
	return nil
}

func (d *daemon) short() string { return fmt.Sprintf("%s%d", d.build[:1], d.number) }

func (d *daemon) usage() (usage, error) {
	u, err := readUsage(d.process.Process.Pid)
	if err != nil {
		log, _ := os.ReadFile(d.path("daemon.log"))
		lines := strings.Split(strings.TrimSpace(string(log)), "\n")
		return u, fmt.Errorf("%s is gone (%w); its log ends:\n%s", d.name, err, strings.Join(lines[max(0, len(lines)-20):], "\n"))
	}
	return u, nil
}

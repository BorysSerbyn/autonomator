package main

import (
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
	process  *exec.Cmd
	frontend frontend
	boots    []boot
	samples  []usage
}

type boot struct{ milliseconds, cpuSeconds float64 }

const (
	timedBoots  = 8
	bootTurn    = 600 * time.Millisecond
	bootWork    = 2 * time.Second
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

func (d *daemon) run(args ...string) error {
	out, err := d.command(args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %w\n%s", d.name, strings.Join(args, " "), err, out)
	}
	return nil
}

func (d *daemon) start() error {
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
		if status, err := d.status(); err == nil && len(status) > 1 {
			return nil
		}
	}
	return fmt.Errorf("%s didn't answer within %s", d.name, bootTimeout)
}

func (d *daemon) stop() error {
	if err := d.process.Process.Signal(syscall.SIGTERM); err != nil {
		return err
	}
	return d.process.Wait()
}

func timeBoots(daemons []*daemon) error {
	began := time.Now()
	buildsInTurn := slices.SortedStableFunc(slices.Values(daemons), func(a, b *daemon) int { return a.number - b.number })
	return each(daemons, func(d *daemon) error {
		return d.timeBoots(began.Add(time.Duration(slices.Index(buildsInTurn, d))*bootTurn), time.Duration(len(daemons))*bootTurn)
	})
}

func (d *daemon) timeBoots(next time.Time, every time.Duration) error {
	for range timedBoots {
		time.Sleep(time.Until(next))
		next = next.Add(every)
		if err := d.stop(); err != nil {
			return fmt.Errorf("stopping %s: %w", d.name, err)
		}
		started := time.Now()
		if err := d.start(); err != nil {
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
	return nil
}

func (d *daemon) eachBoot(value func(boot) float64) []float64 {
	var values []float64
	for _, b := range d.boots {
		values = append(values, value(b))
	}
	return values
}

type statusNode struct {
	Status  struct{ Health string }
	Summary string
}

func (d *daemon) status() ([]statusNode, error) {
	out, err := d.command("status", "--json").Output()
	if err != nil {
		return nil, fmt.Errorf("the status of %s: %w", d.name, err)
	}
	var status struct{ Nodes []statusNode }
	if err := json.Unmarshal(out, &status); err != nil {
		return nil, fmt.Errorf("the status of %s: %w", d.name, err)
	}
	return status.Nodes, nil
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
	u.shown = d.frontend.shown()
	return u, nil
}

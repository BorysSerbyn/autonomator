package loginitems

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

func Labels() map[string]string {
	return map[string]string{"ui": product.BundleID() + ".ui", "scheduler": product.BundleID() + ".scheduler"}
}

func launchdDomain() string { return fmt.Sprintf("gui/%d", os.Getuid()) }

var disabledLine = regexp.MustCompile(`"([^"]+)"\s*=>\s*(disabled|true|enabled|false)`)

func List(labels map[string]string) ([]LoginItem, error) {
	out, err := exec.Command("launchctl", "print-disabled", launchdDomain()).Output()
	if err != nil {
		return nil, fmt.Errorf("launchctl print-disabled: %w", err)
	}
	disabled := map[string]bool{}
	for _, m := range disabledLine.FindAllStringSubmatch(string(out), -1) {
		disabled[m[1]] = m[2] == "disabled" || m[2] == "true"
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	var items []LoginItem
	for name, label := range labels {
		_, statErr := os.Stat(filepath.Join(home, "Library", "LaunchAgents", label+".plist"))
		items = append(items, LoginItem{Name: name, Label: label, Installed: statErr == nil, Enabled: !disabled[label]})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return items, nil
}

func Set(labels map[string]string, on bool) error {
	verb := "disable"
	if on {
		verb = "enable"
	}
	var errs []error
	for _, label := range labels {
		if out, err := exec.Command("launchctl", verb, launchdDomain()+"/"+label).CombinedOutput(); err != nil {
			errs = append(errs, fmt.Errorf("launchctl %s %s: %v: %s", verb, label, err, out))
		}
	}
	return errors.Join(errs...)
}

const UIName = "menu bar app"

var uiExecutable = "AutonomatorUI"

var (
	agentExitWait  = time.Minute
	bootstrapRetry = 2 * time.Second
)

var pidLine = regexp.MustCompile(`(?m)^\s*pid = (\d+)\s*$`)

func launchAgent(label string) (loaded bool, pid int) {
	out, err := exec.Command("launchctl", "print", launchdDomain()+"/"+label).Output()
	if err != nil {
		return false, 0
	}
	if m := pidLine.FindSubmatch(out); m != nil {
		pid, _ = strconv.Atoi(string(m[1]))
	}
	return true, pid
}

func isSchedulerRunning(label string) (bool, error) {
	loaded, _ := launchAgent(label)
	return loaded, nil
}

func bootout(label string) error {
	loaded, pid := launchAgent(label)
	if !loaded {
		return nil
	}
	if out, err := exec.Command("launchctl", "bootout", launchdDomain()+"/"+label).CombinedOutput(); err != nil {
		if still, _ := launchAgent(label); still {
			return fmt.Errorf("launchctl bootout %s: %v: %s", label, err, strings.TrimSpace(string(out)))
		}
	}
	if pid != 0 {
		waitExit(pid, agentExitWait)
	}
	return nil
}

func stopScheduler(label string) error { return bootout(label) }

func startScheduler(label string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	plist := filepath.Join(home, "Library", "LaunchAgents", label+".plist")
	if _, err := os.Stat(plist); err != nil {
		return fmt.Errorf("the scheduler isn't installed (no %s): install %s first", plist, product.Name)
	}
	job := launchdDomain() + "/" + label
	if out, err := exec.Command("launchctl", "print-disabled", launchdDomain()).Output(); err == nil {
		for _, m := range disabledLine.FindAllStringSubmatch(string(out), -1) {
			if m[1] == label && (m[2] == "disabled" || m[2] == "true") {
				if out, err := exec.Command("launchctl", "enable", job).CombinedOutput(); err != nil {
					return fmt.Errorf("launchctl enable %s: %v: %s", label, err, out)
				}
				defer func() { _ = exec.Command("launchctl", "disable", job).Run() }()
			}
		}
	}
	var last error
	for try := 0; try < 5; try++ {
		if try > 0 {
			time.Sleep(bootstrapRetry)
		}
		out, err := exec.Command("launchctl", "bootstrap", launchdDomain(), plist).CombinedOutput()
		if err == nil {
			return nil
		}
		if loaded, _ := launchAgent(label); loaded {
			return nil
		}
		last = fmt.Errorf("launchctl bootstrap %s: %v: %s", label, err, strings.TrimSpace(string(out)))
	}
	return last
}

func stopFrontends(uiLabel, dir string, spare []int) (bool, error) {
	stopped := false
	var errs []error
	if loaded, pid := launchAgent(uiLabel); loaded && !spared(pid, spare) {
		if err := bootout(uiLabel); err != nil {
			errs = append(errs, err)
		} else if pid != 0 {
			stopped = true
		}
	}
	out, err := exec.Command("ps", "-x", "-o", "pid=,comm=").Output()
	if err != nil {
		return stopped, errors.Join(append(errs, fmt.Errorf("ps: %w", err))...)
	}
	for _, pid := range processesRunning(string(out), filepath.Join(dir, uiExecutable)) {
		if spared(pid, spare) {
			continue
		}
		if err := syscall.Kill(pid, syscall.SIGTERM); err == nil {
			stopped = true
		}
	}
	return stopped, errors.Join(errs...)
}

func processesRunning(ps, exe string) []int {
	var pids []int
	for _, line := range strings.Split(ps, "\n") {
		pidText, comm, ok := strings.Cut(strings.TrimSpace(line), " ")
		if !ok || strings.TrimSpace(comm) != exe {
			continue
		}
		if pid, err := strconv.Atoi(pidText); err == nil {
			pids = append(pids, pid)
		}
	}
	return pids
}

func waitExit(pid int, limit time.Duration) {
	deadline := time.Now().Add(limit)
	for syscall.Kill(pid, 0) == nil && time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
	}
}

package loginitems

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/BorysSerbyn/process-automator/core/internal/config"
	"github.com/BorysSerbyn/process-automator/core/internal/filelock"
	"github.com/BorysSerbyn/process-automator/core/internal/product"
	"github.com/BorysSerbyn/process-automator/core/internal/winproc"
)

// On Windows, login items are values under the user's Run key, which the
// installer (install-app.ps1) writes: the tray, and the scheduler (`login-items
// start`, which starts the daemon detached, with no window). Starting at login
// is whether Windows' StartupApproved list (Task Manager's Startup apps)
// has the value turned off. The scheduler is the daemon process holding the
// daemon lock; it's stopped through a named event, then by its PID file.

// Labels are the tray's and the scheduler's Run values.
func Labels() map[string]string {
	return map[string]string{"ui": product.Command + "-tray", "scheduler": product.Command + "-scheduler"}
}

const (
	runKeyPath      = `Software\Microsoft\Windows\CurrentVersion\Run`
	approvedKeyPath = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
)

// runEntries are the user's Run values and whether each starts (tests
// replace it: they never touch the registry).
var runEntries runKey = registryRun{}

type runKey interface {
	// installed is whether the Run value name exists.
	installed(name string) bool
	// approved is whether Windows starts it at login (not turned off).
	approved(name string) bool
	setApproved(name string, on bool) error
}

type registryRun struct{}

func (registryRun) installed(name string) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer func() { _ = k.Close() }()
	_, _, err = k.GetStringValue(name)
	return err == nil
}

// approved: StartupApproved holds a value only for items toggled in Task
// Manager or Settings; its first byte is even when on (2, 6), odd when off.
func (registryRun) approved(name string) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, approvedKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return true
	}
	defer func() { _ = k.Close() }()
	b, _, err := k.GetBinaryValue(name)
	if err != nil || len(b) == 0 {
		return true
	}
	return b[0]&1 == 0
}

func (registryRun) setApproved(name string, on bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, approvedKeyPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer func() { _ = k.Close() }()
	b := make([]byte, 12) // a flag, then when it was turned off (a FILETIME)
	b[0] = 2
	if !on {
		b[0] = 3
		ft := windows.NsecToFiletime(time.Now().UnixNano())
		for i := 0; i < 4; i++ {
			b[4+i] = byte(ft.LowDateTime >> (8 * i))
			b[8+i] = byte(ft.HighDateTime >> (8 * i))
		}
	}
	return k.SetBinaryValue(name, b)
}

// List is whether each item is installed, and starts at login.
func List(labels map[string]string) ([]LoginItem, error) {
	var items []LoginItem
	for name, label := range labels {
		it := LoginItem{Name: name, Label: label, Installed: runEntries.installed(label)}
		it.Enabled = it.Installed && runEntries.approved(label)
		items = append(items, it)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return items, nil
}

// Set turns starting at login on or off for every installed item.
func Set(labels map[string]string, on bool) error {
	var errs []error
	for _, label := range labels {
		if !runEntries.installed(label) {
			continue // not installed (install the app first): nothing starts it
		}
		if err := runEntries.setApproved(label, on); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", label, err))
		}
	}
	return errors.Join(errs...)
}

// UIName is what the frontend is called here.
const UIName = "tray app"

// frontendExecutables are the tray and its windows app, beside the core.
var frontendExecutables = []string{"automator-tray.exe", "automator-windows.exe"}

// schedulerData is the default config's data folder, where the scheduler
// started at login keeps its lock, PID file and log.
func schedulerData() (string, error) {
	cfg, err := config.DefaultPath()
	if err != nil {
		return "", err
	}
	return filepath.Dir(cfg), nil
}

// SchedulerLog is the log the scheduler started by `login-items start`
// writes, in dataDir.
func SchedulerLog(dataDir string) string { return filepath.Join(dataDir, "scheduler.log") }

// SchedulerPIDFile is where the daemon using dataDir writes its PID.
func SchedulerPIDFile(dataDir string) string { return filepath.Join(dataDir, "scheduler.pid") }

// StopEventName is the named event that stops the daemon holding the lock
// at lockPath (one per data folder).
func StopEventName(lockPath string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(lockPath))))
	return `Local\` + product.BundleID() + ".Scheduler.Stop." + hex.EncodeToString(sum[:8])
}

// daemonLock is the daemon's lock in dataDir (engine.Layout.DaemonLock).
func daemonLock(dataDir string) string { return filepath.Join(dataDir, "daemon.lock") }

// lockHeld is whether a daemon holds the lock at path.
func lockHeld(path string) (bool, error) {
	unlock, err := filelock.Lock(path, false)
	if errors.Is(err, filelock.ErrHeld) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	unlock()
	return false, nil
}

func isSchedulerRunning(string) (bool, error) {
	data, err := schedulerData()
	if err != nil {
		return false, err
	}
	return lockHeld(daemonLock(data))
}

// schedulerWait is how long starting and stopping wait for the daemon.
var schedulerWait = 15 * time.Second

// waitLock waits until the lock at path is held (or not), up to schedulerWait.
func waitLock(path string, held bool) bool {
	for deadline := time.Now().Add(schedulerWait); ; {
		if h, err := lockHeld(path); err == nil && h == held {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// startScheduler starts `daemon` detached, with no window, its output
// appended to the scheduler's log.
func startScheduler(string) error {
	data, err := schedulerData()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(data, 0o700); err != nil {
		return err
	}
	log, err := os.OpenFile(SchedulerLog(data), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = log.Close() }()
	cmd := exec.Command(exe, "daemon")
	cmd.Stdout, cmd.Stderr = log, log
	if err := winproc.StartDetached(cmd); err != nil {
		return fmt.Errorf("starting the scheduler: %w", err)
	}
	if !waitLock(daemonLock(data), true) {
		return fmt.Errorf("the scheduler didn't start: see %s", SchedulerLog(data))
	}
	return nil
}

// stopScheduler asks the daemon to stop (its stop event), so its runs
// record how they ended; one that hasn't stopped by schedulerWait is ended.
func stopScheduler(string) error {
	data, err := schedulerData()
	if err != nil {
		return err
	}
	lock := daemonLock(data)
	if name, err := windows.UTF16PtrFromString(StopEventName(lock)); err == nil {
		if ev, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, name); err == nil {
			_ = windows.SetEvent(ev)
			_ = windows.CloseHandle(ev)
			if waitLock(lock, false) {
				return nil
			}
		}
	}
	b, err := os.ReadFile(SchedulerPIDFile(data))
	if err != nil {
		return fmt.Errorf("the scheduler didn't stop, and its PID can't be read: %w", err)
	}
	pid, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 32)
	if err != nil {
		return fmt.Errorf("the scheduler didn't stop, and its PID file is corrupt: %w", err)
	}
	if err := winproc.Terminate(uint32(pid)); err != nil {
		return fmt.Errorf("ending the scheduler (PID %d): %w", pid, err)
	}
	return nil
}

// stopFrontends ends the tray and the windows it opened, running from dir,
// except the processes spared.
func stopFrontends(_, dir string, spare []int) (bool, error) {
	stopped := false
	for i, name := range frontendExecutables {
		for _, pid := range winproc.Running(filepath.Join(dir, name)) {
			if spared(int(pid), spare) {
				continue
			}
			if err := winproc.Terminate(pid); err == nil && i == 0 {
				stopped = true
			}
		}
	}
	return stopped, nil
}

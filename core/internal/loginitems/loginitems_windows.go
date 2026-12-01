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
// has the value turned off. The scheduler is the daemon holding the daemon
// lock; it runs while its named stop event exists, and is stopped through
// it, else by its PID file.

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

// startLock is held while the scheduler is being started, so two starts at
// once (the scheduler's and the tray's Run values, at login) start one.
func startLock(dataDir string) string { return filepath.Join(dataDir, "scheduler-start.lock") }

// WritePID writes this process's PID to the PID file at path.
func WritePID(path string) error { return os.WriteFile(path, []byte(strconv.Itoa(os.Getpid())), 0o600) }

// RemovePID removes the PID file at path if it's this process's, never
// another daemon's.
func RemovePID(path string) {
	if pid, err := readPID(path); err == nil && pid == uint32(os.Getpid()) {
		_ = os.Remove(path)
	}
}

func readPID(path string) (uint32, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	pid, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 32)
	return uint32(pid), err
}

// scheduler is what starting and stopping the daemon does outside the
// app's files (tests replace it: they never start a daemon or end a
// process).
var scheduler schedulerOS = winScheduler{}

type schedulerOS interface {
	// up is whether a daemon runs for the lock at lock: its stop event exists
	// (the daemon holds it open from before it takes the lock until after
	// it lets go). Asking never takes the lock, which would stop a daemon
	// taking it at that moment.
	up(lock string) bool
	// spawn starts `daemon` detached, with no window, its output appended to
	// the scheduler's log in dataDir.
	spawn(dataDir string) error
	// ask sets the stop event of the daemon for lock (false: there's none).
	ask(lock string) bool
	// end ends the daemon pid, and what it started (its runs).
	end(pid uint32) error
}

func isSchedulerRunning(string) (bool, error) {
	data, err := schedulerData()
	if err != nil {
		return false, err
	}
	return scheduler.up(daemonLock(data)), nil
}

// schedulerWait is how long starting and stopping wait for the daemon.
var schedulerWait = 15 * time.Second

// waitUp waits until the daemon for lock runs (or doesn't), up to
// schedulerWait.
func waitUp(lock string, up bool) bool {
	for deadline := time.Now().Add(schedulerWait); ; {
		if scheduler.up(lock) == up {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// startScheduler starts the daemon, one start at a time: one started
// meanwhile is left running.
func startScheduler(string) error {
	data, err := schedulerData()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(data, 0o700); err != nil {
		return err
	}
	unlock, err := filelock.Lock(startLock(data), true)
	if err != nil {
		return err
	}
	defer unlock()
	lock := daemonLock(data)
	if scheduler.up(lock) {
		return nil
	}
	if err := scheduler.spawn(data); err != nil {
		return fmt.Errorf("starting the scheduler: %w", err)
	}
	if !waitUp(lock, true) {
		return fmt.Errorf("the scheduler didn't start: see %s", SchedulerLog(data))
	}
	return nil
}

// stopScheduler asks the daemon to stop (its stop event), so its runs
// record how they ended; one still running after schedulerWait is ended by
// the PID it wrote, with what it started.
func stopScheduler(string) error {
	data, err := schedulerData()
	if err != nil {
		return err
	}
	lock := daemonLock(data)
	if scheduler.ask(lock) && waitUp(lock, false) || !scheduler.up(lock) {
		return nil
	}
	pid, err := readPID(SchedulerPIDFile(data))
	if err != nil {
		return fmt.Errorf("the scheduler didn't stop, and its PID can't be read: %w", err)
	}
	if err := scheduler.end(pid); err != nil {
		return fmt.Errorf("ending the scheduler (PID %d): %w", pid, err)
	}
	return nil
}

type winScheduler struct{}

func (winScheduler) up(lock string) bool { return winproc.EventExists(StopEventName(lock)) }

func (winScheduler) spawn(data string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	log, err := os.OpenFile(SchedulerLog(data), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = log.Close() }()
	cmd := exec.Command(exe, "daemon")
	cmd.Stdout, cmd.Stderr = log, log
	return winproc.StartDetached(cmd)
}

func (winScheduler) ask(lock string) bool {
	name, err := windows.UTF16PtrFromString(StopEventName(lock))
	if err != nil {
		return false
	}
	ev, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, name)
	if err != nil {
		return false
	}
	defer func() { _ = windows.CloseHandle(ev) }()
	return windows.SetEvent(ev) == nil
}

// end ends the daemon pid, once it's known to be this app's (its executable
// is this one, or this one put aside by an update: <name>.exe.old-<n>), and
// every process it started since it started.
func (winScheduler) end(pid uint32) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	image := winproc.ImagePath(pid)
	if !strings.HasPrefix(strings.ToLower(filepath.Base(image)), strings.ToLower(filepath.Base(exe))) {
		return fmt.Errorf("process %d isn't the scheduler (%s)", pid, image)
	}
	since, _ := winproc.Created(pid)
	if err := winproc.Terminate(pid); err != nil {
		return err
	}
	winproc.EndDescendants(pid, since, time.Time{})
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
